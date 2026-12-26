package events

import (
	"testing"
	"time"
)

func TestBackoffBounds(t *testing.T) {
	base := 100 * time.Millisecond
	maxDelay := 1 * time.Second

	tests := []struct {
		name    string
		attempt int
		wantMax time.Duration
	}{
		{name: "attempt 0 clamped to 1", attempt: 0, wantMax: base},
		{name: "attempt 1", attempt: 1, wantMax: base},
		{name: "attempt 2", attempt: 2, wantMax: 2 * base},
		{name: "attempt 4", attempt: 4, wantMax: 8 * base},
		{name: "attempt 10 capped", attempt: 10, wantMax: maxDelay},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			for range 50 {
				got := Backoff(tc.attempt, base, maxDelay)
				if got < 0 || got > tc.wantMax {
					t.Fatalf("Backoff(%d) = %v, want in [0, %v]", tc.attempt, got, tc.wantMax)
				}
			}
		})
	}
}
