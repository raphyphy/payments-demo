# Walkthrough 02a: payment API, state machine, idempotency, saved cards

## What was built

- `internal/payments/card.go`: `PAN` type that redacts itself everywhere (`String`, `GoString`, `Format`, `LogValue`, `MarshalJSON`), Luhn check, PAN normalisation, brand guess, expiry check, and HMAC-SHA256 fingerprinting.
- `internal/payments/state.go`: payment state machine (`CREATED -> AUTHORIZED -> CAPTURED -> SETTLED`, `CREATED -> FAILED`, `AUTHORIZED -> VOIDED`), `Refundable()`, and gateway decline code mapping.
- `internal/gateway`: `Gateway` port and `Sim` in-memory simulator with Stripe-style test PANs (ok, `do_not_honor`, `insufficient_funds`, `stolen_card`, `expired_card`, and `unknown_outcome`), all idempotent by key.
- `migrations/0002_payments.sql`: `cards` (with partial unique index for one live copy per customer), `card_sightings` (same card across customers as a risk signal), `payments` (with `CHECK (refunded_minor BETWEEN 0 AND captured_minor)`), `refunds`, `idempotency_keys`, and the FK from `ledger_txns.payment_id` to `payments.id`.
- `internal/ledger/store.go`: added `PostTx` and `MapError` so capture and refund post to the ledger inside the same DB transaction as the payment update.
- `internal/idempotency/store.go`: Postgres `Idempotency-Key` store supporting `Proceed`, `Replay`, `InFlight` (409), and `Mismatch` (422), plus stale-lock takeover.
- `internal/payments/service.go`: `SaveCard`, `ListCards`, `DeleteCard`, `CreatePayment`, `GetPayment`, `Capture`, `Refund`.
- `internal/api/server.go`: `net/http` server with bearer auth, request logging (route and status only, never headers or bodies), panic recovery, and idempotency middleware that detaches from the client context so disconnects don't leave work half-done.
- `cmd/api/main.go`: entrypoint with graceful shutdown on SIGINT/SIGTERM.
- `internal/api/server_test.go`: Go e2e tests against real Postgres (Testcontainers) covering auth, saved cards (duplicate, cross-customer sighting, expiry, delete/re-save, no PAN in logs), payment lifecycle + ledger balance, concurrent refunds, expiry at charge time, declines, unknown outcome retry, and in-flight 409.

## How a request flows

`POST /payments` with `Idempotency-Key`:
1. `auth` checks the bearer token in constant time and resolves the merchant ID.
2. `decode` reads strict JSON (unknown fields rejected, errors never quote the body).
3. `runIdempotent` hashes the request and calls `idempotency.Begin`:
   - `Mismatch` -> 422
   - `InFlight` -> 409
   - `Replay` -> stored status/body with `Idempotent-Replayed: true`
   - `Proceed` -> runs the handler with a detached timeout context.
4. `CreatePayment` commits the `CREATED` payment row first (the intent), with no DB transaction held across the gateway call.
5. It checks card expiry again at charge time, then calls `gateway.Authorize` with idempotency key `auth:<paymentID>`.
6. On success it transitions `CREATED -> AUTHORIZED`; on decline `CREATED -> FAILED` (402); on unknown outcome it returns 202 and releases the idempotency key so the client can retry safely.

## Key trade-offs

- **Two-phase without DB locks across HTTP:** committing `CREATED` (or reserving `refunded_minor`) before calling the gateway prevents holding row locks during slow network calls, at the cost of extra state transitions and a retry/reconcile path.
- **HMAC fingerprint in `cards`:** protects against brute-forcing a plain SHA-256 of the PAN, while still letting a partial unique index enforce "one live card per customer".
- **Pessimistic row lock (`FOR UPDATE`) for refunds:** serialises concurrent refunds on the same payment so they can never exceed `captured_minor`.

## Weak spots

- No reconciliation worker yet for payments left in `CREATED` or refunds left in `PENDING` after an unknown outcome or crash (that comes in milestone 3 with jobs/outbox).
- `POST /customers/{id}/cards` still receives the raw PAN in transit (PCI scope); in production, client-side tokenisation (e.g. Stripe Elements) avoids this.
- No rate limiting or CORS headers yet (CORS/proxy will be needed for the React UI in milestone 2b).

## Three improvements to try

1. Add a `Void` endpoint (`POST /payments/{id}/void`) for `AUTHORIZED -> VOIDED`.
2. Add a test that simulates a crash between `reserveRefund` and `completeRefund`, then retries with the same `Idempotency-Key` to verify it resumes cleanly.
3. Add a property test over random sequences of authorize, capture, partial refund and retry to assert `refunded_minor <= captured_minor` and net ledger balance matches `captured - refunded`.
