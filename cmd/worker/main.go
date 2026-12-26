// Command worker runs the transactional outbox relay and background job runner.
// It shuts down gracefully on SIGINT/SIGTERM.
package main

import (
	"context"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"payments-demo/internal/events"
	"payments-demo/internal/webhooks"
)

type logPublisher struct {
	logger *slog.Logger
}

func (p logPublisher) Publish(_ context.Context, msg events.Message) error {
	p.logger.Info("outbox published", "id", msg.ID, "topic", msg.Topic, "key", msg.Key)
	return nil
}

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		logger.Error("DATABASE_URL is required")
		os.Exit(1)
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		logger.Error("connect postgres", "error", err)
		os.Exit(1)
	}
	defer pool.Close()

	relay := events.NewOutboxRelay(pool, logPublisher{logger: logger}, 50)
	runner := events.NewJobRunner(pool, map[string]events.JobHandler{
		webhooks.JobTypeProcessWebhook: func(_ context.Context, j events.Job) error {
			logger.Info("processed webhook job", "job_id", j.ID, "attempts", j.Attempts)
			return nil
		},
	})

	logger.Info("worker started")
	ticker := time.NewTicker(500 * time.Millisecond)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			logger.Info("worker shutting down")
			return
		case <-ticker.C:
			if n, err := relay.RelayOnce(ctx); err != nil {
				logger.Error("outbox relay failed", "error", err)
			} else if n > 0 {
				logger.Info("outbox batch relayed", "count", n)
			}
			for {
				worked, err := runner.ProcessNext(ctx)
				if err != nil {
					logger.Error("job runner failed", "error", err)
					break
				}
				if !worked {
					break
				}
			}
		}
	}
}
