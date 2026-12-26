# Agent rules

Read BLUEPRINT.md for the design. Build one milestone at a time, then stop for review.

## Invariants

- Money is int64 minor units plus a currency code. Never floats. Check overflow.
- The ledger is append-only. Every ledger transaction balances per currency.
- No LLM calls or AI SDK imports under internal/payments or internal/ledger. CI enforces it.
- AI agents and MCP tools get read-only access to payment and ledger data.
- Never store or log raw card numbers. Redact PII before any model call.
- A dispute draft is never submitted without human approval.
- No secrets in the repo.

## Standards

- Idiomatic Go, standard library first. Pass context.Context. Wrap errors with %w.
- Every goroutine has a clear owner and shutdown path.
- Table-driven tests. Write a failing test first. Keep diffs small.
- gofmt, go vet ./... and go test -race ./... must pass before a task is done.
- Ask before adding a dependency or changing a spec.
- Record design choices and trade-offs in specs/adr/.
- You write the first version. After each milestone, add docs/walkthrough-NN.md: what was built, how a request flows through it, key trade-offs, weak spots, and three improvements for the author to try.

## Monzo engineering practices

- **Commit messages & PRs**: Small, focused commits. Imperative, present-tense subject line explaining *what* changed; body explains *why* (context, trade-offs, risk, and how it was tested). No vague subjects like "fix bug" or "updates". Keep PRs small and easy to review.
- **Design principles**:
  - Small, cohesive packages and single-responsibility services with clear boundaries and minimal shared state.
  - Explicit over implicit: pass dependencies explicitly, avoid hidden globals or magic init functions, and keep failure modes obvious.
  - Design for idempotency and safe retries on every state-changing operation (especially payments, webhooks, and ledger writes).
  - Prefer immutable, append-only records for financial history rather than mutating balances or events in place.
  - Treat concurrency, partial failure, and network timeouts as normal: use contexts with deadlines, bounded retries with backoff, and explicit ownership for goroutines.
  - Protect the core banking/ledger invariants strictly; keep experimental or AI-assisted features isolated behind read-only interfaces and human approval gates.
- **API & error handling**: Use consistent, typed errors and clear HTTP status codes. Return structured error responses with stable error codes. Never swallow errors or leak internal/PII details in logs or responses.
- **Observability & safety**: Emit structured logs with correlation/trace IDs (never raw PANs, secrets, or unredacted PII). Keep changes safe to roll out and easy to roll back; prefer additive schema migrations.
