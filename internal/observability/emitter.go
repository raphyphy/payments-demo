// Package observability provides the non-blocking, redacted event Emitter
// boundary described in ADR 0002. Every event passes through a Redactor before
// reaching any sink, and sink failures or buffer overflows never fail a request.
package observability

import (
	"context"
	"sync"
	"sync/atomic"
	"time"

	"payments-demo/internal/disputes"
)

// Event is a structured business or funnel telemetry record.
type Event struct {
	Name      string
	TraceID   string
	Timestamp time.Time
	Attrs     map[string]string
}

// Redactor scrubs sensitive fields from an Event before any sink sees it.
type Redactor interface {
	Redact(Event) Event
}

// Sink delivers a redacted Event to a backend (log, PostHog, Datadog, no-op).
type Sink interface {
	Write(ctx context.Context, e Event) error
}

// DefaultRedactor masks PAN-like digit runs and email addresses in all Attrs.
type DefaultRedactor struct{}

// Redact returns a shallow copy of e with all attribute values redacted.
func (DefaultRedactor) Redact(e Event) Event {
	if len(e.Attrs) == 0 {
		return e
	}
	clean := make(map[string]string, len(e.Attrs))
	for k, v := range e.Attrs {
		clean[k] = disputes.RedactPII(v)
	}
	e.Attrs = clean
	return e
}

// Emitter buffers events asynchronously so telemetry never blocks or fails requests.
type Emitter struct {
	ch       chan Event
	redactor Redactor
	sink     Sink
	dropped  atomic.Int64
	sinkErrs atomic.Int64
	closeMu  sync.Mutex
	closed   bool
	wg       sync.WaitGroup
}

// NewEmitter starts one owned background goroutine draining to sink.
// Call Close to flush and shut down cleanly.
func NewEmitter(buffer int, redactor Redactor, sink Sink) *Emitter {
	if buffer <= 0 {
		buffer = 128
	}
	if redactor == nil {
		redactor = DefaultRedactor{}
	}
	e := &Emitter{
		ch:       make(chan Event, buffer),
		redactor: redactor,
		sink:     sink,
	}
	e.wg.Add(1)
	go e.run()
	return e
}

// Emit enqueues an event without blocking. If the buffer is full or the
// emitter is closed, the event is dropped and counted.
func (e *Emitter) Emit(evt Event) bool {
	if evt.Timestamp.IsZero() {
		evt.Timestamp = time.Now().UTC()
	}
	e.closeMu.Lock()
	if e.closed {
		e.closeMu.Unlock()
		e.dropped.Add(1)
		return false
	}
	select {
	case e.ch <- evt:
		e.closeMu.Unlock()
		return true
	default:
		e.closeMu.Unlock()
		e.dropped.Add(1)
		return false
	}
}

func (e *Emitter) run() {
	defer e.wg.Done()
	for evt := range e.ch {
		clean := e.redactor.Redact(evt)
		if e.sink == nil {
			continue
		}
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		if err := e.sink.Write(ctx, clean); err != nil {
			e.sinkErrs.Add(1)
		}
		cancel()
	}
}

// Close closes the queue and waits for buffered events to drain until ctx expires.
func (e *Emitter) Close(ctx context.Context) error {
	e.closeMu.Lock()
	if !e.closed {
		e.closed = true
		close(e.ch)
	}
	e.closeMu.Unlock()

	done := make(chan struct{})
	go func() {
		e.wg.Wait()
		close(done)
	}()
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// Dropped returns the total number of events dropped due to overflow or close.
func (e *Emitter) Dropped() int64 { return e.dropped.Load() }

// SinkErrors returns the total number of sink write failures absorbed.
func (e *Emitter) SinkErrors() int64 { return e.sinkErrs.Load() }
