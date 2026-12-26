# Walkthrough 08 — Observability Boundary, Diagrams & Trade-offs

## What was built
- **Observability boundary** ([emitter.go](file:///c:/Users/rapha/OneDrive/Projects/payments-demo/internal/observability/emitter.go) & [emitter_test.go](file:///c:/Users/rapha/OneDrive/Projects/payments-demo/internal/observability/emitter_test.go)):
  - Implements the `Emitter` / `Redactor` / `Sink` boundary from ADR 0002 with zero vendor SDKs.
  - Non-blocking buffered emission: overflows drop events and increment `Dropped()` rather than blocking payments.
  - Every event passes through `Redactor` before any `Sink` sees it; sink failures are absorbed and counted in `SinkErrors()`.
  - Owned single background goroutine with explicit `Close(ctx)` draining.
- **Documentation** ([README.md](file:///c:/Users/rapha/OneDrive/Projects/payments-demo/README.md)):
  - Added Mermaid architecture and payment-flow sequence diagrams.
  - Documented key trade-offs, updated project layout, and honest status of unmeasured load tests and offline/stubbed external integrations.

## Key trade-offs
- **Bounded async buffer with drop counter**: guarantees telemetry backends can never degrade checkout latency or availability, at the cost of best-effort analytics delivery under sustained overload.
- **No external OTLP/vendor exporters wired yet**: keeps Milestone 8 free of real-world integrations and new dependencies until ready to plug in Jaeger/PostHog/Datadog.

## Weak spots
- OpenTelemetry trace span propagation across HTTP → outbox → worker is not yet wired to Jaeger.
- No live k6 p99 measurements recorded yet (waiting on `k6` installation).

## Three improvements to try
1. Wire OpenTelemetry OTLP exporter to the local Jaeger container (`localhost:16686`) and propagate `traceparent` through `outbox` rows.
2. Add a `net/http` `Sink` adapter for PostHog or Datadog with batched flushing.
3. Run `k6 run loadtest/payments.js` against a live local stack and record measured p50/p95/p99 in `README.md`.
