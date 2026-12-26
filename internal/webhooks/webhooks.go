// Package webhooks verifies signed gateway webhooks and ingests them
// atomically into webhook_events, jobs, and the transactional outbox.
package webhooks

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

const (
	// SignatureHeader carries the webhook timestamp and HMAC-SHA256 signature
	// formatted as "t=<unix>,v1=<hex>".
	SignatureHeader = "X-Webhook-Signature"

	// JobTypeProcessWebhook is the job type created for each accepted webhook.
	JobTypeProcessWebhook = "webhook.process"

	// DefaultMaxSkew is the default allowed clock skew for webhook timestamps.
	DefaultMaxSkew = 5 * time.Minute
)

var (
	ErrMissingSignature = errors.New("webhooks: missing signature header")
	ErrInvalidSignature = errors.New("webhooks: invalid signature")
	ErrStaleTimestamp   = errors.New("webhooks: timestamp outside allowed window")
	ErrInvalidPayload   = errors.New("webhooks: invalid payload")
)

// Event is the minimal envelope parsed from a gateway webhook.
type Event struct {
	ID        string          `json:"id"`
	Type      string          `json:"type"`
	PaymentID string          `json:"payment_id,omitempty"`
	Data      json.RawMessage `json:"data,omitempty"`
}

// Sign computes the SignatureHeader value for payload at ts using secret.
func Sign(secret []byte, ts time.Time, payload []byte) string {
	unix := strconv.FormatInt(ts.UTC().Unix(), 10)
	sig := computeMAC(secret, unix, payload)
	return fmt.Sprintf("t=%s,v1=%s", unix, sig)
}

// Verify checks header against payload using secret and rejects timestamps
// older or newer than maxSkew from now.
func Verify(secret []byte, header string, payload []byte, now time.Time, maxSkew time.Duration) error {
	if strings.TrimSpace(header) == "" {
		return ErrMissingSignature
	}
	if maxSkew <= 0 {
		maxSkew = DefaultMaxSkew
	}
	var tsRaw, sigHex string
	for _, part := range strings.Split(header, ",") {
		k, v, ok := strings.Cut(strings.TrimSpace(part), "=")
		if !ok {
			continue
		}
		switch k {
		case "t":
			tsRaw = v
		case "v1":
			sigHex = v
		}
	}
	if tsRaw == "" || sigHex == "" {
		return ErrInvalidSignature
	}
	unix, err := strconv.ParseInt(tsRaw, 10, 64)
	if err != nil {
		return fmt.Errorf("%w: bad timestamp", ErrInvalidSignature)
	}
	ts := time.Unix(unix, 0).UTC()
	diff := now.UTC().Sub(ts)
	if diff < 0 {
		diff = -diff
	}
	if diff > maxSkew {
		return ErrStaleTimestamp
	}
	expected := computeMAC(secret, tsRaw, payload)
	gotBytes, err := hex.DecodeString(sigHex)
	if err != nil {
		return ErrInvalidSignature
	}
	expBytes, _ := hex.DecodeString(expected)
	if !hmac.Equal(gotBytes, expBytes) {
		return ErrInvalidSignature
	}
	return nil
}

func computeMAC(secret []byte, ts string, payload []byte) string {
	m := hmac.New(sha256.New, secret)
	m.Write([]byte(ts))
	m.Write([]byte("."))
	m.Write(payload)
	return hex.EncodeToString(m.Sum(nil))
}

// Store persists verified webhook events atomically with their processing job
// and outbox record.
type Store struct {
	pool *pgxpool.Pool
}

// NewStore returns a new webhook Store.
func NewStore(pool *pgxpool.Pool) *Store {
	return &Store{pool: pool}
}

// IngestResult reports whether the event was newly stored or already seen.
type IngestResult struct {
	Duplicate bool
}

// Ingest inserts the webhook event, a processing job, and an outbox message
// in a single database transaction. Duplicate (gateway, event_id) pairs are
// ignored idempotently.
func (s *Store) Ingest(ctx context.Context, gateway string, evt Event, raw []byte) (IngestResult, error) {
	if gateway == "" || evt.ID == "" || evt.Type == "" {
		return IngestResult{}, fmt.Errorf("%w: gateway, id, and type are required", ErrInvalidPayload)
	}
	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return IngestResult{}, fmt.Errorf("begin webhook tx: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	tag, err := tx.Exec(ctx, `
		INSERT INTO webhook_events (gateway, event_id, payload)
		VALUES ($1, $2, $3)
		ON CONFLICT (gateway, event_id) DO NOTHING
	`, gateway, evt.ID, raw)
	if err != nil {
		return IngestResult{}, fmt.Errorf("insert webhook_events: %w", err)
	}
	if tag.RowsAffected() == 0 {
		if err := tx.Commit(ctx); err != nil {
			return IngestResult{}, fmt.Errorf("commit duplicate webhook: %w", err)
		}
		return IngestResult{Duplicate: true}, nil
	}

	jobPayload, err := json.Marshal(struct {
		Gateway   string          `json:"gateway"`
		EventID   string          `json:"event_id"`
		Type      string          `json:"type"`
		PaymentID string          `json:"payment_id,omitempty"`
		Data      json.RawMessage `json:"data,omitempty"`
	}{
		Gateway:   gateway,
		EventID:   evt.ID,
		Type:      evt.Type,
		PaymentID: evt.PaymentID,
		Data:      evt.Data,
	})
	if err != nil {
		return IngestResult{}, fmt.Errorf("marshal job payload: %w", err)
	}

	if _, err := tx.Exec(ctx, `
		INSERT INTO jobs (type, payload)
		VALUES ($1, $2)
	`, JobTypeProcessWebhook, jobPayload); err != nil {
		return IngestResult{}, fmt.Errorf("insert webhook job: %w", err)
	}

	partitionKey := evt.PaymentID
	if partitionKey == "" {
		partitionKey = evt.ID
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO outbox (topic, key, payload)
		VALUES ($1, $2, $3)
	`, "payments.webhooks", partitionKey, jobPayload); err != nil {
		return IngestResult{}, fmt.Errorf("insert webhook outbox: %w", err)
	}

	if err := tx.Commit(ctx); err != nil {
		return IngestResult{}, fmt.Errorf("commit webhook tx: %w", err)
	}
	return IngestResult{Duplicate: false}, nil
}
