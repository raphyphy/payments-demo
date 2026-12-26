# Payments Demo

A deterministic payments core in Go (double-entry ledger, idempotent payment API, saved cards via gateway tokenisation) with a React + Vite checkout UI.

See [BLUEPRINT.md](BLUEPRINT.md) for the full design and [AGENTS.md](AGENTS.md) for invariants and standards.

## Prerequisites

- **Go 1.27+** (with `gcc` / MinGW-w64 on Windows for `go test -race`)
- **Docker Desktop** (for Postgres, Redpanda, Jaeger, and Testcontainers)
- **Node.js 22+ / npm** (for the React UI in `web/`)

## Scripts (`Makefile` = Go's `package.json`)

In Go repos, `Makefile` is the standard equivalent of `package.json` `"scripts"`. On Windows (where `make` isn't pre-installed and PowerShell blocks `.ps1` by default), `.\dev.cmd` wraps `dev.ps1` and automatically loads `.env` (creating it from `.env.example` on first run).

| `make` (macOS/Linux) | `.\dev.cmd` (Windows) | What it does |
|----------------------|-----------------------|--------------|
| `make run` | `.\run` (or `.\dev.cmd`) | **One-command start:** Docker infra + migrations + API + React UI |
| `make up` | `.\dev.cmd up` | Start Postgres, Redpanda, and Jaeger |
| `make down` | `.\dev.cmd down` | Stop local infra |
| `make api` | `.\dev.cmd api` | Run migrations and start the payments API (`:8080`) |
| `make web` | `.\dev.cmd web` | Run the React checkout UI (`http://localhost:5173`) |
| `make test` | `.\dev.cmd test` | Run Go `-race` tests + Vitest UI tests |
| `make check` | `.\dev.cmd check` | Run `go vet`, Go tests, UI tests, and UI build |

## Quick start (Windows)

From the repo root, one command starts Docker (Postgres, Redpanda, Jaeger), creates `.env` if missing, runs SQL migrations, and starts both the Go API (`:8080`) and React UI (`http://localhost:5173`):

```powershell
.\run
```

*(If you want a shell alias so `run` works without `.\`, run `Set-Alias run "$PWD\run.cmd"` in PowerShell.)*

## Quick start (macOS / Linux)

### 1. Start local infrastructure

```sh
docker compose up -d --wait
```

Services (all bound to `127.0.0.1`):
- Postgres: `localhost:5432`
- Redpanda (Kafka API): `localhost:19092`
- Jaeger UI: `http://localhost:16686`

### 2. Run the payments API

Set the required environment variables (no secrets are committed to the repo):

**bash / zsh:**
```sh
export DATABASE_URL="postgres://payments_owner:local-dev-only@127.0.0.1:5432/payments?sslmode=disable"
export CARD_FINGERPRINT_KEY="dev-only-change-me-32-bytes-long!"
export API_KEYS="dev-key:m_dev"
go run ./cmd/api
```

**PowerShell:**
```powershell
$env:DATABASE_URL="postgres://payments_owner:local-dev-only@127.0.0.1:5432/payments?sslmode=disable"
$env:CARD_FINGERPRINT_KEY="dev-only-change-me-32-bytes-long!"
$env:API_KEYS="dev-key:m_dev"
go run ./cmd/api
```

The API listens on `:8080` by default (override with `ADDR`).

### 3. Run the checkout UI

In a second terminal:

```sh
cd web
npm install   # first time only
npm run dev
```

Open `http://localhost:5173`. Vite proxies `/api/*` to `http://127.0.0.1:8080`. The default API key in the UI is `dev-key`.

### 4. Test cards (local gateway simulator)

| Card number | Behaviour |
|-------------|-----------|
| `4242424242424242` | Succeeds |
| `4000000000000002` | Declined (`do_not_honor`) |
| `4000000000009995` | Declined (`insufficient_funds`) |
| `4000000000009987` | Declined (`stolen_card`) |
| `4000000000000069` | Declined (`expired_card`) |
| `4000000000000259` | First attempt returns `202 outcome_unknown`; retry with same `Idempotency-Key` succeeds |

## Running tests

```sh
# Go unit, property, and Testcontainers e2e tests (needs Docker running)
go test -race ./...

# UI tests (Vitest)
cd web && npm test
```

## Architecture

```mermaid
flowchart LR
    UI["React Checkout & Wallet UI (web/)"] --> API["Payments API (cmd/api)"]
    GW["Gateway / Webhook Sim"] --> API
    API --> PG[("Postgres\n(ledger, payments, cards,\nwebhooks, outbox, jobs)")]
    PG --> Worker["Worker (cmd/worker)\nOutbox Relay & Job Runner + DLQ"]
    Worker --> Broker["Event Publisher\n(log / Redpanda adapter)"]
    PG -. "Read-only Reader" .-> MCP["MCP Server (cmd/mcp)"]
    MCP --> Agent["Dispute Drafter\n(schema, citation & PII guards)"]
    Agent --> Human["Human Approval Gate"]
```

```mermaid
sequenceDiagram
    participant C as Customer UI
    participant A as Payments API
    participant G as Gateway Sim
    participant D as Postgres
    C->>A: POST /customers/{id}/cards (PAN, expiry, CVC)
    A->>G: Tokenise PAN
    G-->>A: gateway_token
    A->>D: Store token, last4, HMAC fingerprint (never PAN)
    C->>A: POST /payments (Idempotency-Key, card_id)
    A->>D: Commit intent + idempotency lock
    A->>G: Authorise(gateway_token, Idempotency-Key)
    G-->>A: Authorized
    A->>D: Update payment + append balanced ledger entries
    A-->>C: 201 Payment
```

## Key trade-offs

- **Postgres as single source of truth** (see [ADR 0004](specs/adr/0004-postgres-vs-cassandra.md)): ACID transactions let us enforce balanced double-entry ledger postings via deferred constraint triggers and guarantee atomic webhook/job/outbox writes.
- **Strict core / AI boundary**: `internal/archtest` fails CI if `internal/payments` or `internal/ledger` ever imports an AI/LLM package. AI tools (`internal/mcp`) are strictly read-only, and `internal/disputes` enforces human approval and grounded citations in code.
- **No real-world external integrations yet**: `cmd/worker` uses a pluggable `Publisher` (default log publisher), `cmd/mcp` uses a stub `Reader`, and `internal/disputes` uses a `Drafter` interface so the entire system and CI eval suite run deterministically offline.
- **Load test status**: `loadtest/payments.js` models 12 req/s (average) and 120 req/s (peak) with `p95 < 250ms` / `p99 < 500ms` thresholds; `k6` is not yet installed in this environment, so no p99 numbers are reported here.

## Project layout

- `cmd/api` — payments API server
- `cmd/worker` — transactional outbox relay and job runner with DLQ
- `cmd/mcp` — read-only MCP stdio JSON-RPC adapter
- `internal/money` — checked `int64` minor-unit arithmetic
- `internal/ledger` — append-only double-entry ledger
- `internal/payments` — saved cards, state machine, payment service
- `internal/gateway` — gateway interface and local simulator
- `internal/idempotency` — Postgres `Idempotency-Key` store
- `internal/webhooks` — HMAC-SHA256 webhook verification and atomic ingestion
- `internal/events` — outbox relay, job runner with jittered backoff, DLQ, consumer dedupe
- `internal/mcp` — read-only MCP tools (`get_transaction_trace`, `fetch_customer_history`, `check_velocity_signals`)
- `internal/disputes` — dispute state machine, citation checks, PII redaction, human approval gate
- `internal/evals` — CI eval suite (strict schema, invented IDs, PII leaks, prompt injection)
- `internal/observability` — non-blocking, redacted `Emitter` / `Sink` boundary
- `internal/api` — `net/http` handlers and Go e2e tests
- `internal/archtest` — invariant test forbidding AI imports in core packages
- `loadtest/` — k6 load test scripts
- `migrations/` — embedded SQL migrations
- `web/` — React + TypeScript + Vite checkout & wallet UI
- `specs/` — design specs and ADRs
- `docs/` — milestone walkthroughs (`walkthrough-00.md` through `walkthrough-08.md`)
