# Walkthrough 04 — k6 Load Test

## What was built
- **k6 script** ([payments.js](file:///c:/Users/rapha/OneDrive/Projects/payments-demo/loadtest/payments.js)):
  - Models the `BLUEPRINT.md` §7 design figures with `constant-arrival-rate` scenarios:
    - `SCENARIO=average`: 12 payments/s for 30s (default)
    - `SCENARIO=peak`: 120 payments/s for 30s
  - `setup()` saves a Luhn-valid Visa test card once per run.
  - Each iteration runs `POST /payments` → `POST /payments/{id}/capture` → `GET /payments/{id}` with unique `Idempotency-Key` headers.
  - Thresholds: `http_req_failed < 1%`, `p(95) < 250ms`, `p(99) < 500ms`.

## How to run it
1. Start Postgres, API, and UI (`.\run.cmd` or `go run ./cmd/api`).
2. Install [k6](https://k6.io/docs/get-started/installation/).
3. Run:
   ```powershell
   $env:BASE_URL="http://localhost:8080"
   $env:API_KEY="dev-key"
   k6 run loadtest/payments.js
   # or peak:
   $env:SCENARIO="peak"
   k6 run loadtest/payments.js
   ```

> **Note**: `k6` is not installed in this environment, so no p99 numbers were recorded or fabricated here.

## Key trade-offs & expected bottlenecks
- **Constant-arrival-rate** exposes queue buildup and tail latency better than fixed VUs.
- **Expected first bottlenecks**:
  1. Postgres `pgxpool` size vs. concurrent peak requests.
  2. Deferred constraint trigger cost on `ledger_entries` at 460 rows/s.
  3. Row contention on `idempotency_keys` if tests reuse keys, or hot merchant accounts in `ledger_entries`.

## Three improvements to try
1. Install `k6`, run both `average` and `peak` scenarios, and record the measured p50/p95/p99 and error rate in `README.md`.
2. Add a mixed scenario that includes concurrent refunds and duplicate idempotency-key replays.
3. Export k6 metrics or compare Postgres `pg_stat_statements` before and after tuning `pgxpool` `MaxConns` and indexes.
