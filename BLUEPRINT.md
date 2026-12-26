# Agentic Payments and Dispute Resolution Engine

A deterministic payments core, plus constrained and observable AI that drafts chargeback evidence.

Stack: Go, net/http, pgx, Postgres, Kafka API (Redpanda locally, franz-go), OpenTelemetry, Jaeger, official MCP Go SDK, Testcontainers, rapid (property tests), k6 (load).

## 1. Requirements

- Authorise, capture and refund payments (full capture, partial refunds).
- Keep a balanced double-entry ledger.
- Ingest signed gateway webhooks (local simulator first, then Stripe test mode).
- Draft dispute rebuttals for human approval.
- Never double charge.
- Checkout with saved cards: a customer saves a card once and reuses it. Raw card numbers never touch our storage or logs (see ADR 0001).
- Handle conflict and failure paths: duplicate card, expired card, gateway declines.

## 2. Services

One Go module, three binaries:

- `cmd/api`: payments API, webhooks, ledger.
- `cmd/worker`: outbox relay and event consumers.
- `cmd/dispute-agent`: evidence drafting. Also serve the MCP tools from `cmd/mcp`, a small read-only adapter.

## 3. APIs

```
POST /payments                 (Idempotency-Key)
POST /payments/{id}/capture    (Idempotency-Key)
POST /payments/{id}/refunds    (Idempotency-Key)
GET  /payments/{id}
POST /webhooks/{gateway}
GET  /disputes/{id}
POST   /customers/{id}/cards       (Idempotency-Key) tokenise via gateway vault, store metadata
GET    /customers/{id}/cards
DELETE /customers/{id}/cards/{card_id}
```

`POST /payments` takes a `card_id` (a saved card) instead of raw card data.

Card error responses:

```
409 card_duplicate   same fingerprint already saved for this customer; body has existing card_id
422 card_expired     expiry month/year is in the past (checked on save and again at charge time)
402 card_declined    gateway declined; reason in {expired_card, insufficient_funds, do_not_honor, stolen_card}
POST /disputes/{id}/approve    (authenticated human only)
```

### 3.1 UI

A React + Vite single-page app in `web/` (see ADR 0003). It's a static bundle that talks to the API over HTTP, and it never sees raw card numbers except in the card form, which posts straight to `POST /customers/{id}/cards`.

- Checkout: enter a card, save it, pick a saved card, pay.
- Saved cards: list, delete, and clear messages for duplicate, expired and declined cards.
- Payment status page, and later a small admin view (ledger, event trail).

## 4. Storage

```
payments(id, merchant_id, customer_id, amount_minor, currency, status, version, gateway_ref)
refunds(id, payment_id, amount_minor, status)
ledger_txns(id, payment_id, kind, source_ref, created_at, unique(kind, source_ref))
ledger_entries(id, txn_id, account, direction, amount_minor, currency)
idempotency_keys(merchant_id, key, request_hash, status, response, pk(merchant_id, key))
webhook_events(gateway, event_id, payload, received_at, pk(gateway, event_id))
outbox(id, topic, key, payload, created_at, published_at)
jobs(id, type, payload, attempts, run_at, locked_until, status, last_error)
consumed_events(consumer, event_id, pk(consumer, event_id))
cards(id, customer_id, gateway, gateway_token, brand, last4, exp_month, exp_year, fingerprint, created_at, deleted_at, unique(customer_id, fingerprint) where deleted_at is null)
disputes(id, payment_id, gateway_ref, status, due_at, draft jsonb, approved_by)
evidence(id, payment_id, kind, content jsonb)
```

- Enforce balanced transactions with a deferred constraint trigger.
- `cards.fingerprint` is HMAC-SHA256(PAN) with a server-side key from the environment. No PAN, CVC or full expiry string is ever persisted or logged. The same fingerprint on a different customer is allowed and recorded as a risk signal.
- The app role has no UPDATE or DELETE on ledger tables.
- ADR: why Postgres here, and what would change with Cassandra (partition keys, no multi-row transactions across partitions).

## 5. State machines

- Payment: CREATED -> AUTHORIZED -> CAPTURED -> SETTLED, plus CREATED -> FAILED and AUTHORIZED -> VOIDED.
- FAILED carries a `failure_reason` (card_expired, expired_card, insufficient_funds, do_not_honor, stolen_card, gateway_error).
- Dispute (captured or settled payments only): OPEN -> DRAFTED -> APPROVED -> SUBMITTED -> WON | LOST.
- Total refunds never exceed the captured amount, including under concurrency.

## 6. Reliability

- Idempotency: same key and body replays the response, different body returns 422, in-flight returns 409.
- Gateway calls: commit intent, call with an idempotency key, record the result. No DB transaction across the call. Reconcile unknown outcomes.
- Webhooks: verify HMAC and timestamp, store event and job in one transaction, return 2xx. Handle duplicates and out-of-order events.
- Events: transactional outbox to Kafka, at-least-once, consumers dedupe. Partition by payment ID.
- Retries and DLQ: exponential backoff with jitter, dead-letter after max attempts, replay command.
- Shutdown: drain in-flight requests and consumers.

## 7. Scale assumptions (design figures, not measured)

|                             | Average | Peak (10x) |
|-----------------------------|---------|------------|
| Payments (1M/day)           | 12/s    | 120/s      |
| Ledger rows (4 per payment) | 46/s    | 460/s      |

About 1.2 GB of ledger per day at 300 bytes a row. ADR for partitioning and hot accounts.

## 8. AI layer

- MCP tools, typed and read-only: `get_transaction_trace`, `fetch_customer_history`, `check_velocity_signals`.
- A dispute event triggers evidence gathering and a schema-validated draft.
- Every ID cited must exist in the evidence. Check in code.
- Customer messages are untrusted data, never instructions.
- Cheap model to classify, stronger model to draft. Names in config.
- Timeouts, circuit breaker, token cap per dispute.
- Prompt caching: static rules, tools and schema first with the cache breakpoint there; evidence last. Log cache read tokens.

## 8.1 Testing

- Unit tests: table-driven, next to the code, run with `-race`. Property tests (rapid) for the ledger.
- Integration tests: Testcontainers with real Postgres and Redpanda.
- E2E (Go): start the API and worker against Testcontainers and call them over HTTP. They cover duplicate card, expired card, declined card, idempotent replay, concurrent refunds, and killing the worker mid-flight.
- UI: Vitest for components. Playwright browser e2e for the checkout flows, run against the real API.

## 9. Observability

Trace webhook -> outbox -> Kafka -> consumer -> LLM call. Track ledger imbalance, DLQ depth, consumer lag, p99 latency, tokens and cost per dispute.

Observability is a service boundary, not a vendor (see ADR 0002):

- OpenTelemetry for traces and metrics (Jaeger locally).
- Business and funnel events go through an internal `Emitter` interface. Back ends (PostHog, Datadog, log, no-op) are adapters chosen in config. No vendor SDK is required; adapters use net/http.
- Every event passes through a `Redactor` stage before any sink. Redactors are pluggable (built-in rules, or an external PII library).
- Sink failures never fail a request: events are buffered, dropped on overflow, and counted.

## 10. Milestones

0. Go module, docker-compose.yml (Postgres, Redpanda, Jaeger), CI.
1. specs/001-ledger-invariants.md, migrations, ledger, property and concurrency tests.
2. Payment API, state machine, idempotency, saved cards (vault, duplicate, expiry, declines), React checkout UI, Go e2e tests.
3. Webhook simulator, jobs, outbox, Kafka consumers, DLQ, failure tests (kill the worker mid-flight).
4. k6 load test, fix the bottlenecks, record p99.
5. MCP tools.
6. specs/002-agentic-disputes.md, agent, approval endpoint.
7. Evals in CI (schema, invented IDs, PII leaks, prompt injection).
8. Tracing, Mermaid diagrams, README with measured results and trade-offs.

Milestones 0-4 are the priority. They stand on their own without the AI layer.
