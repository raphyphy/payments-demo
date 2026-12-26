// Command api serves the payments API and saved-card endpoints.
package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"payments-demo/internal/api"
	"payments-demo/internal/db"
	"payments-demo/internal/gateway"
	"payments-demo/internal/idempotency"
	"payments-demo/internal/ledger"
	"payments-demo/internal/payments"
	"payments-demo/migrations"
)

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	if err := run(logger); err != nil {
		logger.Error("api stopped with error", "err", err)
		os.Exit(1)
	}
}

func run(logger *slog.Logger) error {
	dsn := os.Getenv("DATABASE_URL")
	fpKey := os.Getenv("CARD_FINGERPRINT_KEY")
	apiKeys := os.Getenv("API_KEYS") // comma-separated key:merchant pairs
	addr := os.Getenv("ADDR")
	if addr == "" {
		addr = ":8080"
	}
	if dsn == "" || len(fpKey) < 32 || apiKeys == "" {
		return errors.New("DATABASE_URL, CARD_FINGERPRINT_KEY (>=32 bytes) and API_KEYS are required")
	}
	merchants := map[string]string{}
	for _, pair := range strings.Split(apiKeys, ",") {
		k, m, ok := strings.Cut(strings.TrimSpace(pair), ":")
		if !ok || k == "" || m == "" {
			return errors.New("API_KEYS entries must be key:merchant")
		}
		merchants[k] = m
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if os.Getenv("AUTO_MIGRATE") != "false" {
		mc, err := pgx.Connect(ctx, dsn)
		if err != nil {
			return err
		}
		if err := db.Migrate(ctx, mc, migrations.FS); err != nil {
			_ = mc.Close(ctx)
			return err
		}
		_ = mc.Close(ctx)
	}

	poolCfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		return err
	}
	if os.Getenv("DB_SET_APP_ROLE") != "false" {
		poolCfg.AfterConnect = func(ctx context.Context, c *pgx.Conn) error {
			_, err := c.Exec(ctx, "SET ROLE payments_app")
			return err
		}
	}
	pool, err := pgxpool.NewWithConfig(ctx, poolCfg)
	if err != nil {
		return err
	}
	defer pool.Close()

	svc, err := payments.NewService(payments.Config{
		Pool:           pool,
		Ledger:         ledger.NewStore(pool),
		Gateway:        gateway.NewSim(nil),
		GatewayName:    "sim",
		FingerprintKey: []byte(fpKey),
	})
	if err != nil {
		return err
	}

	srv := &http.Server{
		Addr: addr,
		Handler: api.New(api.Config{
			Service:     svc,
			Idempotency: idempotency.NewStore(pool, 30*time.Second),
			Logger:      logger,
			Merchants:   merchants,
		}).Handler(),
		ReadHeaderTimeout: 5 * time.Second,
	}

	errCh := make(chan error, 1)
	go func() {
		logger.Info("api listening", "addr", addr)
		errCh <- srv.ListenAndServe()
	}()

	select {
	case err := <-errCh:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		return srv.Shutdown(shutdownCtx)
	}
}
