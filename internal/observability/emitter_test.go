package observability

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"
)

type memSink struct {
	mu     sync.Mutex
	events []Event
	err    error
	block  chan struct{}
}

func (s *memSink) Write(_ context.Context, e Event) error {
	if s.block != nil {
		<-s.block
	}
	if s.err != nil {
		return s.err
	}
	s.mu.Lock()
	s.events = append(s.events, e)
	s.mu.Unlock()
	return nil
}

func TestEmitterRedactsAndDrains(t *testing.T) {
	sink := &memSink{}
	em := NewEmitter(8, DefaultRedactor{}, sink)

	ok := em.Emit(Event{
		Name:    "payment.created",
		TraceID: "tr_1",
		Attrs: map[string]string{
			"note":  "card 4242 4242 4242 4242 for alice@example.com",
			"state": "AUTHORIZED",
		},
	})
	if !ok {
		t.Fatal("expected Emit to succeed")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := em.Close(ctx); err != nil {
		t.Fatalf("Close() = %v", err)
	}

	if len(sink.events) != 1 {
		t.Fatalf("len(events) = %d, want 1", len(sink.events))
	}
	got := sink.events[0].Attrs["note"]
	if strings.Contains(got, "4242") || strings.Contains(got, "alice@example.com") {
		t.Fatalf("PII leaked to sink: %s", got)
	}
}

func TestEmitterCountsSinkErrorsAndDrops(t *testing.T) {
	block := make(chan struct{})
	sink := &memSink{err: errors.New("sink down"), block: block}
	em := NewEmitter(1, DefaultRedactor{}, sink)

	// Fill worker + buffer of 1, then overflow.
	em.Emit(Event{Name: "e1"})
	em.Emit(Event{Name: "e2"})
	em.Emit(Event{Name: "e3"})
	em.Emit(Event{Name: "e4"})

	close(block)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := em.Close(ctx); err != nil {
		t.Fatalf("Close() = %v", err)
	}

	if em.Dropped() == 0 {
		t.Fatal("expected dropped count > 0 on overflow")
	}
	if em.SinkErrors() == 0 {
		t.Fatal("expected sink error count > 0")
	}
}
