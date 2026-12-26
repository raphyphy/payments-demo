// Package testdb starts one Postgres container per test process (Testcontainers)
// and hands out a fresh, migrated database per test.
package testdb

import (
	"context"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/wait"

	"payments-demo/internal/db"
	"payments-demo/migrations"
)

const (
	user     = "postgres"
	password = "test-only" // throwaway container, never reachable outside the test run
)

var (
	once     sync.Once
	baseDSN  string // DSN without database name, e.g. postgres://u:p@host:port
	startErr error
	counter  atomic.Int64
)

// DB gives a test an owner pool (migrations, raw SQL) and an app pool that
// runs as the restricted payments_app role (INSERT/SELECT only on the ledger).
type DB struct {
	Owner *pgxpool.Pool
	App   *pgxpool.Pool
}

func start() {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	ctr, err := testcontainers.GenericContainer(ctx, testcontainers.GenericContainerRequest{
		ContainerRequest: testcontainers.ContainerRequest{
			Image:        "postgres:17-alpine",
			ExposedPorts: []string{"5432/tcp"},
			Env:          map[string]string{"POSTGRES_PASSWORD": password, "POSTGRES_USER": user},
			Cmd:          []string{"postgres", "-c", "fsync=off", "-c", "max_connections=300"},
			WaitingFor: wait.ForLog("database system is ready to accept connections").
				WithOccurrence(2).WithStartupTimeout(2 * time.Minute),
		},
		Started: true,
	})
	if err != nil {
		startErr = fmt.Errorf("start postgres container: %w", err)
		return
	}
	host, err := ctr.Host(ctx)
	if err != nil {
		startErr = fmt.Errorf("container host: %w", err)
		return
	}
	port, err := ctr.MappedPort(ctx, "5432/tcp")
	if err != nil {
		startErr = fmt.Errorf("container port: %w", err)
		return
	}
	baseDSN = fmt.Sprintf("postgres://%s:%s@%s:%s", user, password, host, port.Port())
}

// New returns a fresh migrated database. It skips the test if Docker is not
// available.
func New(t *testing.T) *DB {
	t.Helper()
	testcontainers.SkipIfProviderIsNotHealthy(t)
	once.Do(start)
	if startErr != nil {
		t.Fatalf("testdb: %v", startErr)
	}
	ctx := context.Background()

	name := fmt.Sprintf("t%d_%d", time.Now().UnixNano(), counter.Add(1))
	admin, err := pgx.Connect(ctx, baseDSN+"/postgres")
	if err != nil {
		t.Fatalf("connect admin: %v", err)
	}
	if _, err := admin.Exec(ctx, "CREATE DATABASE "+name); err != nil {
		t.Fatalf("create database: %v", err)
	}
	_ = admin.Close(ctx)

	dsn := baseDSN + "/" + name
	mc, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatalf("connect owner: %v", err)
	}
	if err := db.Migrate(ctx, mc, migrations.FS); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	_ = mc.Close(ctx)

	owner, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatalf("owner pool: %v", err)
	}
	appCfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		t.Fatalf("parse config: %v", err)
	}
	appCfg.MaxConns = 50
	appCfg.AfterConnect = func(ctx context.Context, c *pgx.Conn) error {
		_, err := c.Exec(ctx, "SET ROLE payments_app")
		return err
	}
	app, err := pgxpool.NewWithConfig(ctx, appCfg)
	if err != nil {
		t.Fatalf("app pool: %v", err)
	}
	t.Cleanup(func() { app.Close(); owner.Close() })
	return &DB{Owner: owner, App: app}
}
