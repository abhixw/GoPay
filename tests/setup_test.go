// Package tests holds integration tests that need a real PostgreSQL server.
// They are skipped unless TEST_DATABASE_URL is set.
package tests

import (
	"context"
	"crypto/rand"
	"net/url"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"gopay/internal/config"
	"gopay/internal/database"
)

// migrateMu makes parallel tests take turns migrating. goose holds one lock per
// database and retries it only every few seconds, so contention is very slow.
var migrateMu sync.Mutex

// newSchema returns a pool that works inside a new, empty schema. Each test
// gets its own, so tests run in parallel and never touch existing tables.
func newSchema(t *testing.T) *pgxpool.Pool {
	t.Helper()
	baseURL := os.Getenv("TEST_DATABASE_URL")
	if baseURL == "" {
		t.Skip("TEST_DATABASE_URL is not set")
	}

	ctx := context.Background()
	schema := "test_" + strings.ToLower(rand.Text())

	admin, err := pgx.Connect(ctx, baseURL)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	t.Cleanup(func() { _ = admin.Close(ctx) })
	if _, err := admin.Exec(ctx, "CREATE SCHEMA "+schema); err != nil {
		t.Fatalf("create schema: %v", err)
	}
	t.Cleanup(func() {
		if _, err := admin.Exec(ctx, "DROP SCHEMA "+schema+" CASCADE"); err != nil {
			t.Errorf("drop schema: %v", err)
		}
	})

	u, err := url.Parse(baseURL)
	if err != nil {
		t.Fatal("TEST_DATABASE_URL must be a postgres:// URL")
	}
	q := u.Query()
	q.Set("search_path", schema)
	u.RawQuery = q.Encode()

	pool, err := database.Connect(ctx, config.Database{
		URL: u.String(), MaxConns: 4, MaxConnLifetime: time.Minute, MaxConnIdleTime: time.Minute, ConnectTimeout: 5 * time.Second,
	})
	if err != nil {
		t.Fatalf("Connect() error = %v", err)
	}
	t.Cleanup(pool.Close)
	return pool
}

// newDB returns a pool on a fully migrated schema.
func newDB(t *testing.T) *pgxpool.Pool {
	t.Helper()
	pool := newSchema(t)

	migrateMu.Lock()
	defer migrateMu.Unlock()
	migrator, err := database.NewMigrator(pool)
	if err != nil {
		t.Fatalf("NewMigrator() error = %v", err)
	}
	defer migrator.Close()
	if _, err := migrator.Up(context.Background()); err != nil {
		t.Fatalf("migrate up: %v", err)
	}
	return pool
}
