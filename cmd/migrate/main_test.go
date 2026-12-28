package main

import (
	"context"
	"crypto/rand"
	"net/url"
	"os"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
)

func TestRunRejectsBadInput(t *testing.T) {
	t.Setenv("DATABASE_URL", "")
	if err := run(nil); err == nil || err.Error() != usage {
		t.Errorf("run() with no command = %v, want the usage text", err)
	}
	if err := run([]string{"up"}); err == nil || !strings.Contains(err.Error(), "DATABASE_URL") {
		t.Errorf("run(up) without DATABASE_URL = %v, want an error naming it", err)
	}
}

// TestRun applies and reverts migrations inside its own schema.
func TestRun(t *testing.T) {
	baseURL := os.Getenv("TEST_DATABASE_URL")
	if baseURL == "" {
		t.Skip("TEST_DATABASE_URL is not set")
	}
	ctx := context.Background()
	db, err := pgx.Connect(ctx, baseURL)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	t.Cleanup(func() { _ = db.Close(ctx) })

	schema := "test_" + strings.ToLower(rand.Text())
	if _, err := db.Exec(ctx, "CREATE SCHEMA "+schema); err != nil {
		t.Fatalf("create schema: %v", err)
	}
	t.Cleanup(func() {
		if _, err := db.Exec(ctx, "DROP SCHEMA "+schema+" CASCADE"); err != nil {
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
	t.Setenv("DATABASE_URL", u.String())

	version := func() (v int) {
		if err := db.QueryRow(ctx, "SELECT max(version_id) FROM "+schema+".goose_db_version").Scan(&v); err != nil {
			t.Fatalf("read version: %v", err)
		}
		return v
	}

	if err := run([]string{"up"}); err != nil {
		t.Fatalf("up: %v", err)
	}
	latest := version()
	if latest == 0 {
		t.Fatal("up applied nothing")
	}
	if err := run([]string{"up"}); err != nil || version() != latest {
		t.Errorf("second up: error %v, version %d; want no change from %d", err, version(), latest)
	}
	if err := run([]string{"status"}); err != nil {
		t.Errorf("status: %v", err)
	}
	if err := run([]string{"down"}); err != nil || version() != latest-1 {
		t.Errorf("down: error %v, version %d; want only %d reverted", err, version(), latest)
	}
	if err := run([]string{"sideways"}); err == nil || !strings.Contains(err.Error(), "unknown command") {
		t.Errorf("unknown command: error = %v", err)
	}
}
