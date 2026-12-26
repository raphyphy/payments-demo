package webhooks

import (
	"errors"
	"testing"
	"time"
)

func TestVerify(t *testing.T) {
	secret := []byte("whsec_test_secret")
	now := time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC)
	payload := []byte(`{"id":"evt_1","type":"payment.settled","payment_id":"pay_1"}`)

	validHeader := Sign(secret, now, payload)

	tests := []struct {
		name    string
		secret  []byte
		header  string
		payload []byte
		now     time.Time
		wantErr error
	}{
		{
			name:    "valid signature",
			secret:  secret,
			header:  validHeader,
			payload: payload,
			now:     now.Add(2 * time.Minute),
			wantErr: nil,
		},
		{
			name:    "missing header",
			secret:  secret,
			header:  "",
			payload: payload,
			now:     now,
			wantErr: ErrMissingSignature,
		},
		{
			name:    "wrong secret",
			secret:  []byte("wrong"),
			header:  validHeader,
			payload: payload,
			now:     now,
			wantErr: ErrInvalidSignature,
		},
		{
			name:    "tampered payload",
			secret:  secret,
			header:  validHeader,
			payload: []byte(`{"id":"evt_1","type":"payment.failed"}`),
			now:     now,
			wantErr: ErrInvalidSignature,
		},
		{
			name:    "stale timestamp",
			secret:  secret,
			header:  validHeader,
			payload: payload,
			now:     now.Add(10 * time.Minute),
			wantErr: ErrStaleTimestamp,
		},
		{
			name:    "future timestamp beyond skew",
			secret:  secret,
			header:  validHeader,
			payload: payload,
			now:     now.Add(-10 * time.Minute),
			wantErr: ErrStaleTimestamp,
		},
		{
			name:    "malformed header",
			secret:  secret,
			header:  "garbage",
			payload: payload,
			now:     now,
			wantErr: ErrInvalidSignature,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			err := Verify(tc.secret, tc.header, tc.payload, tc.now, DefaultMaxSkew)
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("Verify() error = %v, want %v", err, tc.wantErr)
			}
		})
	}
}
