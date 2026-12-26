# Walkthrough 07 — CI Evals (Schema, Citations, PII, Prompt Injection)

## What was built
- **Eval harness** ([evals.go](file:///c:/Users/rapha/OneDrive/Projects/payments-demo/internal/evals/evals.go)):
  - `ParseAndValidateDraft`: strict JSON decoding (`DisallowUnknownFields`), PII leak check (`CheckNoPII`), and grounded citation check (`disputes.ValidateDraft`).
  - `FrameUntrustedData`: redacts PII and escapes delimiter breakouts before wrapping customer messages as untrusted data.
  - `CheckDraftAgainstInjection`: flags drafts claiming auto-approval or bypassing human review.
- **CI test suite** ([evals_test.go](file:///c:/Users/rapha/OneDrive/Projects/payments-demo/internal/evals/evals_test.go)): table-driven Go tests running automatically on every `go test -race ./...` with zero network or LLM calls.

## Key trade-offs
- **Deterministic offline evals**: fast, flake-free CI gates that verify every safety boundary in code before any real LLM is ever connected.

## Weak spots
- Phrase-based prompt-injection checks are defence-in-depth, not a replacement for the code-enforced state machine and read-only MCP boundaries.

## Three improvements to try
1. Add a golden-file corpus of adversarial chargeback messages in `internal/evals/testdata/`.
2. Track eval pass rates and latency when a real `Drafter` adapter is added later.
3. Add a fuzz test (`FuzzFrameUntrustedData`) to ensure closing delimiters and PII can never slip through.
