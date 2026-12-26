# ADR 0004: Postgres for the ledger, and what would change with Cassandra

Status: Accepted (2026-12-26)

## Decision

The ledger and payment state live in Postgres.

## Why Postgres here

- Balance is a multi-row invariant: all entries of a transaction must net to zero per currency. A deferred constraint trigger checks it at COMMIT, so an unbalanced transaction can't exist.
- Idempotency (`unique(kind, source_ref)`), the refund cap and the outbox all need a single atomic transaction across several tables and rows.
- At the design peak (460 ledger rows/s, about 1.2 GB/day) a single primary is comfortable. Partitioning by time is enough to keep it manageable.
- Privileges and triggers give us "append-only" inside the database, not just in app code.

## What would change with Cassandra

- **No multi-partition transactions.** Lightweight transactions only cover one partition. A debit and a credit on different accounts can't commit atomically, so the "every transaction balances" invariant would move into application logic: write-ahead intent records, sagas, and reconciliation jobs that find and repair half-written transactions.
- **Partition keys follow queries.** Likely `(account, day_bucket)` for balances and statements, and `(payment_id)` for a payment's entries. Each query pattern needs its own table, so the same entry is written two or three times (denormalised), and those copies can drift.
- **Balances can't be a cheap `SUM`.** We'd keep running balances in counters or periodic snapshot rows, and accept eventual consistency.
- **Hot accounts** (one merchant or a fee account taking most writes) become hot partitions. The fix is to shard the account key (`account#0..N`) and sum at read time. Postgres has the same hot-row problem, but fixes it with row-level options like batching, sharded sub-accounts or deferred aggregation.
- **Uniqueness and idempotency** would rely on LWT (`IF NOT EXISTS`), which is slower and only works within one partition.
- **Append-only** becomes a convention (no code issues updates), not something the database enforces.
- What we'd gain: horizontal write scale and multi-region availability. At our scale, that doesn't outweigh the lost invariants.

## Revisit when

Sustained writes exceed what one Postgres primary can do after batching and partitioning (order of 10k+ ledger rows/s), or multi-region active-active writes become a requirement.

## Still to write

A separate ADR for table partitioning and hot-account handling (milestone 4, once we have load-test numbers).
