# Walkthrough 05 — Read-Only MCP Tools

## What was built
- **Read-only MCP package** ([tools.go](file:///c:/Users/rapha/OneDrive/Projects/payments-demo/internal/mcp/tools.go)):
  - Strictly read-only `Reader` interface and `Server` exposing the three tools from `BLUEPRINT.md` §8:
    - `get_transaction_trace`
    - `fetch_customer_history`
    - `check_velocity_signals`
  - Rejects unknown or mutating tool calls and missing required arguments with `ErrInvalidInput`.
  - No raw card numbers or PII fields are exposed.
- **Stdio JSON-RPC adapter** ([main.go](file:///c:/Users/rapha/OneDrive/Projects/payments-demo/cmd/mcp/main.go)): handles `tools/list` and `tools/call` over stdin/stdout with a stub `Reader` until a real Postgres read-only role adapter is wired in.
- **Unit tests** ([tools_test.go](file:///c:/Users/rapha/OneDrive/Projects/payments-demo/internal/mcp/tools_test.go)): table-driven tests verifying tool catalog and input validation.

## Key trade-offs
- **Stdlib-only JSON-RPC adapter**: avoids adding an external MCP SDK dependency before approval, while keeping the tool schemas and `Reader` interface identical.
- **Stub reader in `cmd/mcp`**: keeps Milestone 5 free of real-world/live DB wiring while preserving strict read-only boundaries.

## Weak spots
- `cmd/mcp` currently returns stub data until backed by a Postgres read-only `Reader`.
- No correlation/trace IDs are propagated across stdio calls yet.

## Three improvements to try
1. Add a Postgres-backed `Reader` using a `SELECT`-only DB role.
2. Swap the minimal stdio loop for the official MCP Go SDK once approved.
3. Add trace context propagation and structured audit logging on every tool call.
