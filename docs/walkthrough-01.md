# Walkthrough 01: ledger and its invariants

## What was built

- [specs/001-ledger-invariants.md](../specs/001-ledger-invariants.md): the invariants L1-L7 and how each one is enforced.
- `internal/money`: `Money` (int64 minor units + currency) with checked `Add`/`Sub` that return `ErrOverflow` instead of wrapping.
- `internal/ledger`: `Txn`/`Entry` types, `Validate()` (app-side checks), and `Store.Post` / `Store.Balance` (Postgres via pgx).
- `migrations/0001_ledger.sql`: tables, CHECK constraints, a deferred constraint trigger for balance, triggers that reject UPDATE/DELETE/TRUNCATE, and the `payments_app` role (INSERT and SELECT only).
- `internal/db.Migrate`: small embedded-SQL migration runner with an advisory lock.
- `internal/testdb`: Testcontainers helper, one Postgres container per test run and a fresh migrated database per test.
- ADR 0004: Postgres vs Cassandra.
- New dependencies (approved): `pgx/v5`, `rapid`, `testcontainers-go`.

## How a request flows

`Store.Post(txn)`:
1. `Validate()`: needs kind and source_ref, at least 2 entries, positive amounts, valid direction and currency, debits equal credits per currency (checked arithmetic).
2. Begin a DB transaction. `INSERT INTO ledger_txns ... ON CONFLICT (kind, source_ref) DO NOTHING RETURNING id`.
3. If no row came back, the event was posted before: load the stored entries and compare. Same content returns the existing ID with `Replayed=true`. Different content returns `ErrSourceRefConflict`.
4. Otherwise insert all entries in one batch, then COMMIT. The deferred triggers run at commit and re-check balance in SQL. A failure surfaces as `ErrUnbalanced` or `ErrTooFewEntries`, and nothing is written.

## Test results

`gofmt`, `go vet ./...` and `go test -race ./...` pass. The nine ledger tests ran against a real Postgres 17 container, none skipped. They cover:
- Replay and conflict.
- Raw-SQL unbalanced, cross-currency, single-entry and zero-entry inserts, all rejected by the database.
- The app role gets permission denied on UPDATE/DELETE/TRUNCATE; the owner is stopped by the trigger.
- 40 goroutines posting the same `source_ref` result in exactly one transaction.
- 200 concurrent distinct posts, with the trial balance at 0.
- Two rapid property tests: random balanced transactions always post and the ledger nets to zero, and random unbalanced ones never persist.

## Key trade-offs

- Balance is checked twice, in Go and in SQL. The Go check gives fast, clear errors. The SQL check is the authority and catches any bug or raw-SQL writer.
- The balance trigger fires per entry row, so a transaction with N entries runs the check N times. That's cheap at 2-4 entries but it's the first thing to measure in milestone 4.
- The owner role is blocked from mutation by triggers. That protects against mistakes, but a superuser can still drop the triggers. Real tamper-evidence would need hash chaining or an external audit trail.
- `payment_id` has no foreign key yet. The `payments` table arrives in milestone 2.

## Weak spots

- `Balance` scans all entries of an account. It's fine now and will be slow for hot accounts. Running balances or snapshots are the likely fix.
- The property tests exercise unbalanced input only through the Go check. The database path is covered by the fixed raw-SQL cases, not randomised.
- CI hasn't run yet. It should work on `ubuntu-latest`, which has Docker.
- `payments_app` is a `NOLOGIN` group role. Nothing yet grants it to a real login role, and that's deployment work for milestone 2 or 3.
- The accounts are free-form strings, with no chart of accounts to validate them.

## Three improvements to try

1. Add a `Reverse(txnID)` method that posts a mirror transaction with `kind = reversal`, and property-test that post then reverse returns every balance to the start.
2. Randomise the database-path test: generate unbalanced transactions and insert them through raw SQL to check the trigger's behaviour, not only the Go validator.
3. Add a `ledger_balances` table updated by the same insert transaction (or a snapshot job), then compare it to `SUM` with a periodic reconciliation check that exports a "ledger imbalance" metric.
