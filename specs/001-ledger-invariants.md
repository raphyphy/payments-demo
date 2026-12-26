# Spec 001: Ledger invariants

Status: Draft for review (milestone 1)

## Model

- `Money` = `int64` minor units + ISO-4217 currency code (3 upper-case letters). No floats anywhere. All arithmetic is checked and returns `ErrOverflow` instead of wrapping.
- A **ledger transaction** (`ledger_txns`) has a `payment_id`, a `kind` (e.g. `capture`, `refund`), and a `source_ref` (the business event that caused it, e.g. a refund ID or gateway event ID).
- A transaction has **entries** (`ledger_entries`): `account`, `direction` (`D` debit or `C` credit), `amount_minor > 0`, `currency`.

## Invariants

| # | Invariant | Enforced by |
|---|-----------|-------------|
| L1 | Every transaction has at least 2 entries. | App validation; deferred constraint trigger on `ledger_txns`. |
| L2 | For each transaction and each currency, sum(debits) = sum(credits). | App validation (checked arithmetic); deferred constraint trigger on `ledger_entries` (the authority). |
| L3 | Entry amounts are strictly positive; direction is `D` or `C`; currency is 3 upper-case letters. | App validation; table CHECK constraints. |
| L4 | The ledger is append-only. | App role has `INSERT, SELECT` only; `BEFORE UPDATE/DELETE/TRUNCATE` triggers reject changes even for the table owner. |
| L5 | `unique(kind, source_ref)`: posting the same business event twice has no effect. | Unique constraint. Same content returns the existing txn (`Replayed=true`). Different content returns `ErrSourceRefConflict`. |
| L6 | Corrections are new reversing transactions, never edits. | Convention + L4. |
| L7 | A balance is computed from entries; overflow of `int64` is an error, not a wrap. | `Store.Balance`. |

## Behaviour

- `Post(ctx, txn)` runs in one DB transaction. The deferred triggers fire at COMMIT, so an unbalanced transaction fails with `ErrUnbalanced` and nothing is written.
- Concurrent `Post` calls with the same `(kind, source_ref)` produce exactly one transaction.
- `payment_id` is not a foreign key yet; the `payments` table arrives in milestone 2, where the FK is added.

## Tests

- Unit (table-driven): money arithmetic and overflow; transaction validation.
- Property (rapid): random balanced transactions always post; the sum of all entries per currency is zero; random unbalanced ones never persist.
- Integration (Testcontainers Postgres): DB trigger rejects unbalanced rows inserted by raw SQL; app role cannot UPDATE or DELETE; the owner can't either, because of the triggers.
- Concurrency: many goroutines posting the same `source_ref` yield one transaction; many different ones all succeed and stay balanced.

## Non-goals (this milestone)

Account chart, hot-account sharding, multi-currency FX. Those get ADRs later.
