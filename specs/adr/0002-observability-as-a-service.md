# ADR 0002: Observability as a vendor-neutral service

Status: Accepted (2026-12-26)

## Context

We want product and funnel analytics (PostHog's free tier today, maybe Datadog tomorrow) alongside OpenTelemetry tracing. Switching vendors shouldn't touch business code. Events must have PII removed before they leave the process.

## Decision

- Traces and metrics: OpenTelemetry. Jaeger locally, and any OTLP back end in other environments.
- Business events go through `internal/observability`:

```go
type Event struct {
    Name       string
    DistinctID string            // pseudonymous ID, never an email or card number
    Props      map[string]any
    At         time.Time
}

type Redactor interface { Redact(ctx context.Context, e Event) (Event, error) }
type Sink     interface { Send(ctx context.Context, batch []Event) error }
type Emitter  interface { Emit(ctx context.Context, e Event) } // never returns an error
```

- Pipeline: `Emit` -> redactor chain -> bounded buffer -> one owned goroutine that batches -> fan-out to the configured sinks.
- Sinks are adapters (`posthog`, `datadog`, `log`, `noop`) selected by config and written with net/http. There's no vendor SDK and no new module dependency.
- Redactors are pluggable: built-in rules (card number patterns with Luhn check, email, phone, an allow-list of property keys), or an adapter that wraps an external PII library or service.
- If a redactor fails, the event is dropped (fail closed). It's never sent unredacted.
- If a sink fails, it doesn't count as a request error. The sink retries with backoff, then drops the batch, and drop and error counts are exported as OTel metrics.
- Shutdown: `Close(ctx)` flushes the buffer within the deadline. The batching goroutine is owned by the emitter and stops when `Close` is called.

## Trade-offs

- Dropping events under back-pressure protects request latency but loses analytics. Ledger and audit data never travel this path.
- Using hand-written HTTP adapters instead of SDKs means less dependency surface, but we have to track vendor API changes ourselves.
