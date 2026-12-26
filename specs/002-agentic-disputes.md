# 002 — Agentic Dispute Resolution Invariants

## Goal
Draft chargeback rebuttal evidence using read-only payment/ledger data while keeping humans strictly in control of submission.

## Invariants
1. **Valid payment status**: Disputes may only be opened on `CAPTURED` or `SETTLED` payments.
2. **State machine**:
   - `OPEN -> DRAFTED -> APPROVED -> SUBMITTED -> WON | LOST`
   - Skipping `APPROVED` (e.g. `DRAFTED -> SUBMITTED`) is forbidden.
3. **Human approval gate**: A dispute draft is never submitted without a non-empty authenticated human `approved_by` identity.
4. **Grounded citations**: Every evidence ID cited in a draft must exist in the gathered evidence set. Invented IDs are rejected in code.
5. **PII redaction**: Card-number-like digit sequences and email addresses are redacted before any model call.
6. **Untrusted input**: Customer messages are treated strictly as data, never as instructions.
7. **Boundary isolation**: No LLM or AI SDK imports exist under `internal/payments` or `internal/ledger`.
