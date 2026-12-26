// Package idempotency stores Idempotency-Key state: same key and body replays
// the stored response, a different body is a mismatch (422), and a request
// that is still running is in flight (409).
package idempotency

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Outcome of Begin.
type Outcome int

const (
	Proceed  Outcome = iota // caller owns the key and must run, then Finish or Release
	Replay                  // a finished response exists; return it
	InFlight                // another request owns the key right now
	Mismatch                // same key, different request body
)

// State is the result of Begin.
type State struct {
	Outcome Outcome
	Code    int    // Replay only
	Body    []byte // Replay only (JSON)
}

// Store keeps idempotency keys in Postgres.
type Store struct {
	pool  *pgxpool.Pool
	stale time.Duration
}

// NewStore returns a Store. An in-flight key older than stale is assumed to
// belong to a crashed request and can be taken over (the work it resumes is
// itself idempotent: deterministic IDs and gateway idempotency keys).
func NewStore(pool *pgxpool.Pool, stale time.Duration) *Store {
	return &Store{pool: pool, stale: stale}
}

// Begin claims (merchant, key) for a request with the given hash.
func (s *Store) Begin(ctx context.Context, merchant, key, hash string) (State, error) {
	tag, err := s.pool.Exec(ctx,
		`INSERT INTO idempotency_keys (merchant_id, key, request_hash, status)
		 VALUES ($1, $2, $3, 'in_flight') ON CONFLICT (merchant_id, key) DO NOTHING`,
		merchant, key, hash)
	if err != nil {
		return State{}, fmt.Errorf("claim idempotency key: %w", err)
	}
	if tag.RowsAffected() == 1 {
		return State{Outcome: Proceed}, nil
	}

	var (
		gotHash, status string
		code            *int
		body            []byte
	)
	err = s.pool.QueryRow(ctx,
		`SELECT request_hash, status, response_code, response
		   FROM idempotency_keys WHERE merchant_id = $1 AND key = $2`,
		merchant, key).Scan(&gotHash, &status, &code, &body)
	if errors.Is(err, pgx.ErrNoRows) {
		return s.Begin(ctx, merchant, key, hash) // released between our two statements
	}
	if err != nil {
		return State{}, fmt.Errorf("load idempotency key: %w", err)
	}
	if gotHash != hash {
		return State{Outcome: Mismatch}, nil
	}
	if status == "done" && code != nil {
		return State{Outcome: Replay, Code: *code, Body: body}, nil
	}

	tag, err = s.pool.Exec(ctx,
		`UPDATE idempotency_keys SET locked_at = now()
		  WHERE merchant_id = $1 AND key = $2 AND status = 'in_flight'
		    AND locked_at < now() - make_interval(secs => $3)`,
		merchant, key, s.stale.Seconds())
	if err != nil {
		return State{}, fmt.Errorf("take over idempotency key: %w", err)
	}
	if tag.RowsAffected() == 1 {
		return State{Outcome: Proceed}, nil
	}
	return State{Outcome: InFlight}, nil
}

// Finish stores the response and marks the key done.
func (s *Store) Finish(ctx context.Context, merchant, key string, code int, body []byte) error {
	_, err := s.pool.Exec(ctx,
		`UPDATE idempotency_keys SET status = 'done', response_code = $3, response = $4::jsonb
		  WHERE merchant_id = $1 AND key = $2`, merchant, key, code, string(body))
	if err != nil {
		return fmt.Errorf("finish idempotency key: %w", err)
	}
	return nil
}

// Release deletes an in-flight key so the client can retry with the same key
// (used when the outcome is unknown or the server failed).
func (s *Store) Release(ctx context.Context, merchant, key string) error {
	_, err := s.pool.Exec(ctx,
		`DELETE FROM idempotency_keys WHERE merchant_id = $1 AND key = $2 AND status = 'in_flight'`,
		merchant, key)
	if err != nil {
		return fmt.Errorf("release idempotency key: %w", err)
	}
	return nil
}
