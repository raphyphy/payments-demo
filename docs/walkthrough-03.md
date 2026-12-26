# Walkthrough 03 — Webhooks, Outbox, Jobs & DLQ

## What was built
- **Migration** ([0003_events_jobs.sql](file:///c:/Users/rapha/OneDrive/Projects/payments-demo/migrations/0003_events_jobs.sql)): adds `webhook_events`, `outbox`, `jobs` (with DLQ status `'dead'`), and `consumed_events`, with least-privilege grants to `payments_app`.
- **Webhooks** ([webhooks.go](file:///c:/Users/rapha/OneDrive/Projects/payments-demo/internal/webhooks/webhooks.go)): HMAC-SHA256 `Sign`/`Verify` with timestamp skew checks (`X-Webhook-Signature: t=<unix>,v1=<hex>`), plus atomic `Store.Ingest` writing `webhook_events`, `jobs`, and `outbox` in one Postgres transaction with `ON CONFLICT DO NOTHING` idempotency.
- **Events & Jobs** ([events.go](file:///c:/Users/rapha/OneDrive/Projects/payments-demo/internal/events/events.go)):
  - `OutboxRelay` using `FOR UPDATE SKIP LOCKED` and a pluggable `Publisher` interface.
  - `JobRunner` leasing ready or expired-lease jobs, retrying with exponential backoff + full jitter, and moving exhausted jobs to `status = 'dead'` (DLQ).
  - `ReplayDead` to requeue a dead-lettered job.
  - `ConsumeOnce` for idempotent event consumption backed by `consumed_events`.
- **Worker binary** ([main.go](file:///c:/Users/rapha/OneDrive/Projects/payments-demo/cmd/worker/main.go)): runs the outbox relay and job runner loops with graceful `SIGINT`/`SIGTERM` shutdown.
- **Tests**: table-driven unit tests for webhook HMAC/timestamp verification and exponential backoff bounds.

## How a request flows
1. Gateway calls the webhook endpoint with `X-Webhook-Signature: t=<unix>,v1=<hex>`.
2. `webhooks.Verify` checks the timestamp window and constant-time HMAC equality.
3. `webhooks.Store.Ingest` atomically inserts into `webhook_events`, `jobs`, and `outbox`. Duplicate `(gateway, event_id)` deliveries are ignored without side effects.
4. `cmd/worker` polls `outbox` (`FOR UPDATE SKIP LOCKED`), publishes via `Publisher`, and marks rows `published_at`.
5. `cmd/worker` leases `jobs`, runs handlers, retries failures with jittered backoff, and moves exhausted jobs to `dead` for manual replay via `ReplayDead`.

## Key trade-offs
- **Pluggable `Publisher` instead of adding `franz-go` yet**: honors the rule to ask before adding new dependencies while keeping the transactional outbox contract identical to Kafka/Redpanda.
- **Postgres-backed job queue**: avoids extra infrastructure for local dev while `FOR UPDATE SKIP LOCKED` handles multi-worker concurrency and lease expiry recovers from mid-flight worker crashes.

## Weak spots
- `cmd/api` does not yet wire `POST /webhooks/{gateway}` into `Server.Handler()`.
- `cmd/worker` uses `logPublisher` until `franz-go` (Redpanda/Kafka) is approved and wired in.
- Integration tests against Testcontainers Postgres (including killing a worker mid-flight) have not been added yet.

## Three improvements to try
1. Wire `POST /webhooks/{gateway}` in `internal/api/server.go` with per-gateway signing secrets from env.
2. Add Testcontainers integration tests for duplicate webhooks, lease-expiry recovery, DLQ transition, and `ReplayDead`.
3. Add a `franz-go` `Publisher` adapter for Redpanda once approved.
