# Walkthrough 06 — Agentic Disputes Spec & Approval Gate

## What was built
- **Spec** ([002-agentic-disputes.md](file:///c:/Users/rapha/OneDrive/Projects/payments-demo/specs/002-agentic-disputes.md)): records the dispute lifecycle, citation grounding, PII redaction, untrusted input, and human approval invariants.
- **Disputes package** ([disputes.go](file:///c:/Users/rapha/OneDrive/Projects/payments-demo/internal/disputes/disputes.go)):
  - Strict state machine (`OPEN -> DRAFTED -> APPROVED -> SUBMITTED -> WON | LOST`).
  - Human approval gate requiring non-empty `approved_by` for `APPROVED` and `SUBMITTED`.
  - `ValidateDraft` rejecting empty summaries, missing citations, and invented evidence IDs.
  - `RedactPII` masking PAN-like digit runs and email addresses before any model call.
  - `Drafter` interface so no real LLM SDK or network call is needed yet.
- **Unit tests** ([disputes_test.go](file:///c:/Users/rapha/OneDrive/Projects/payments-demo/internal/disputes/disputes_test.go)): table-driven coverage for transitions, citation checks, and PII redaction.

## Key trade-offs
- **Interface-only `Drafter`**: keeps Milestone 6 offline and deterministic with zero external API calls or new dependencies.
- **Regex PII redaction**: fast, zero-dependency baseline before any external model call; can be swapped for a richer redactor later.

## Weak spots
- HTTP endpoint `POST /disputes/{id}/approve` and `disputes`/`evidence` DB migration are not wired yet.

## Three improvements to try
1. Add migration `0004_disputes.sql` for `disputes` and `evidence` tables.
2. Wire `GET /disputes/{id}` and `POST /disputes/{id}/approve` into `internal/api/server.go`.
3. Add a prompt-injection and schema eval suite in Milestone 7.
