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
