// Package events implements the transactional outbox relay, job runner with
// bounded retries and DLQ, and idempotent event consumption.
package events

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"math/rand/v2"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Message is an event read from the transactional outbox.
type Message struct {
	ID      int64
	Topic   string
	Key     string
	Payload json.RawMessage
}

// Publisher publishes outbox messages to a broker (Kafka/Redpanda, or an
// in-memory/log adapter in local dev and tests).
type Publisher interface {
	Publish(ctx context.Context, msg Message) error
}

// OutboxRelay polls unpublished outbox rows and hands them to a Publisher.
type OutboxRelay struct {
	pool      *pgxpool.Pool
	publisher Publisher
	batchSize int
}

// NewOutboxRelay returns an OutboxRelay.
func NewOutboxRelay(pool *pgxpool.Pool, publisher Publisher, batchSize int) *OutboxRelay {
	if batchSize <= 0 {
		batchSize = 50
	}
	return &OutboxRelay{
		pool:      pool,
		publisher: publisher,
		batchSize: batchSize,
	}
}

// RelayOnce publishes up to batchSize unpublished outbox rows inside a
// transaction using FOR UPDATE SKIP LOCKED so multiple relays never fight.
func (r *OutboxRelay) RelayOnce(ctx context.Context) (int, error) {
	tx, err := r.pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return 0, fmt.Errorf("begin outbox tx: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	rows, err := tx.Query(ctx, `
		SELECT id, topic, key, payload
		FROM outbox
		WHERE published_at IS NULL
		ORDER BY id ASC
		LIMIT $1
		FOR UPDATE SKIP LOCKED
	`, r.batchSize)
	if err != nil {
		return 0, fmt.Errorf("select outbox: %w", err)
	}
	var msgs []Message
	for rows.Next() {
		var m Message
		if err := rows.Scan(&m.ID, &m.Topic, &m.Key, &m.Payload); err != nil {
			rows.Close()
			return 0, fmt.Errorf("scan outbox: %w", err)
		}
		msgs = append(msgs, m)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return 0, fmt.Errorf("iterate outbox: %w", err)
	}

	published := 0
	for _, m := range msgs {
		if err := r.publisher.Publish(ctx, m); err != nil {
			return published, fmt.Errorf("publish outbox %d: %w", m.ID, err)
		}
		if _, err := tx.Exec(ctx, `UPDATE outbox SET published_at = now() WHERE id = $1`, m.ID); err != nil {
			return published, fmt.Errorf("mark outbox %d published: %w", m.ID, err)
		}
		published++
	}

	if err := tx.Commit(ctx); err != nil {
		return 0, fmt.Errorf("commit outbox tx: %w", err)
	}
	return published, nil
}

// Job is a row leased from the jobs table.
type Job struct {
	ID          string
	Type        string
	Payload     json.RawMessage
	Attempts    int
	MaxAttempts int
}

// JobHandler processes a single job.
type JobHandler func(ctx context.Context, job Job) error

// JobRunner leases ready jobs, executes handlers, retries with exponential
// backoff + jitter, and moves exhausted jobs to the DLQ (status = 'dead').
type JobRunner struct {
	pool      *pgxpool.Pool
	handlers  map[string]JobHandler
	leaseTime time.Duration
	baseDelay time.Duration
	maxDelay  time.Duration
}

// NewJobRunner returns a JobRunner with safe defaults.
func NewJobRunner(pool *pgxpool.Pool, handlers map[string]JobHandler) *JobRunner {
	return &JobRunner{
		pool:      pool,
		handlers:  handlers,
		leaseTime: 30 * time.Second,
		baseDelay: 500 * time.Millisecond,
		maxDelay:  30 * time.Second,
	}
}

// Backoff computes exponential backoff with full jitter for the given attempt (1-based).
func Backoff(attempt int, base, maxDelay time.Duration) time.Duration {
	if attempt < 1 {
		attempt = 1
	}
	exp := math.Pow(2, float64(attempt-1))
	d := time.Duration(float64(base) * exp)
	if d > maxDelay || d <= 0 {
		d = maxDelay
	}
	if d <= 0 {
		return 0
	}
	return time.Duration(rand.Int64N(int64(d) + 1))
}

// ProcessNext leases one ready (or expired-lease) job, runs its handler, and
// updates status to 'done', 'pending' (with backoff), or 'dead' (DLQ).
// Returns (true, nil) if a job was processed, (false, nil) if the queue was empty.
func (r *JobRunner) ProcessNext(ctx context.Context) (bool, error) {
	tx, err := r.pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return false, fmt.Errorf("begin lease tx: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var j Job
	err = tx.QueryRow(ctx, `
		WITH next_job AS (
			SELECT id
			FROM jobs
			WHERE (status = 'pending' AND run_at <= now())
			   OR (status = 'processing' AND locked_until <= now())
			ORDER BY run_at ASC, id ASC
			LIMIT 1
			FOR UPDATE SKIP LOCKED
		)
		UPDATE jobs
		SET status = 'processing',
		    locked_until = now() + $1::interval,
		    attempts = attempts + 1,
		    updated_at = now()
		FROM next_job
		WHERE jobs.id = next_job.id
		RETURNING jobs.id, jobs.type, jobs.payload, jobs.attempts, jobs.max_attempts
	`, fmt.Sprintf("%d milliseconds", r.leaseTime.Milliseconds())).Scan(
		&j.ID, &j.Type, &j.Payload, &j.Attempts, &j.MaxAttempts,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("lease job: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return false, fmt.Errorf("commit lease tx: %w", err)
	}

	handler, ok := r.handlers[j.Type]
	if !ok {
		return true, r.failJob(ctx, j, fmt.Errorf("no handler registered for job type %q", j.Type))
	}
	if err := handler(ctx, j); err != nil {
		return true, r.failJob(ctx, j, err)
	}

	if _, err := r.pool.Exec(ctx, `
		UPDATE jobs
		SET status = 'done', locked_until = NULL, last_error = NULL, updated_at = now()
		WHERE id = $1
	`, j.ID); err != nil {
		return true, fmt.Errorf("mark job %s done: %w", j.ID, err)
	}
	return true, nil
}

func (r *JobRunner) failJob(ctx context.Context, j Job, cause error) error {
	if j.Attempts >= j.MaxAttempts {
		_, err := r.pool.Exec(ctx, `
			UPDATE jobs
			SET status = 'dead', locked_until = NULL, last_error = $2, updated_at = now()
			WHERE id = $1
		`, j.ID, cause.Error())
		if err != nil {
			return fmt.Errorf("move job %s to dlq: %w", j.ID, err)
		}
		return nil
	}
	delay := Backoff(j.Attempts, r.baseDelay, r.maxDelay)
	_, err := r.pool.Exec(ctx, `
		UPDATE jobs
		SET status = 'pending',
		    locked_until = NULL,
		    run_at = now() + $2::interval,
		    last_error = $3,
		    updated_at = now()
		WHERE id = $1
	`, j.ID, fmt.Sprintf("%d milliseconds", delay.Milliseconds()), cause.Error())
	if err != nil {
		return fmt.Errorf("reschedule job %s: %w", j.ID, err)
	}
	return nil
}

// ReplayDead moves a dead-lettered job back to pending with attempts reset.
func ReplayDead(ctx context.Context, pool *pgxpool.Pool, jobID string) (bool, error) {
	tag, err := pool.Exec(ctx, `
		UPDATE jobs
		SET status = 'pending', attempts = 0, run_at = now(), locked_until = NULL, updated_at = now()
		WHERE id = $1 AND status = 'dead'
	`, jobID)
	if err != nil {
		return false, fmt.Errorf("replay dead job %s: %w", jobID, err)
	}
	return tag.RowsAffected() == 1, nil
}

// ConsumeOnce records (consumer, eventID) in consumed_events and invokes fn
// only if the event has not already been consumed by that consumer.
func ConsumeOnce(ctx context.Context, pool *pgxpool.Pool, consumer, eventID string, fn func(context.Context) error) (bool, error) {
	tx, err := pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return false, fmt.Errorf("begin consume tx: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	tag, err := tx.Exec(ctx, `
		INSERT INTO consumed_events (consumer, event_id)
		VALUES ($1, $2)
		ON CONFLICT (consumer, event_id) DO NOTHING
	`, consumer, eventID)
	if err != nil {
		return false, fmt.Errorf("insert consumed_events: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return false, tx.Commit(ctx)
	}
	if err := fn(ctx); err != nil {
		return false, err
	}
	if err := tx.Commit(ctx); err != nil {
		return false, fmt.Errorf("commit consume tx: %w", err)
	}
	return true, nil
}
