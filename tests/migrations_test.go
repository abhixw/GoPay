package tests

import (
	"context"
	"slices"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"gopay/internal/database"
)

func tables(t *testing.T, pool *pgxpool.Pool) []string {
	t.Helper()
	rows, err := pool.Query(context.Background(), `
		SELECT table_name::text FROM information_schema.tables
		WHERE table_schema = current_schema() AND table_name <> 'goose_db_version'
		ORDER BY table_name`)
	if err != nil {
		t.Fatalf("list tables: %v", err)
	}
	names, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		t.Fatalf("list tables: %v", err)
	}
	return names
}

func TestMigrationsUpAndDown(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	pool := newSchema(t)

	migrateMu.Lock()
	defer migrateMu.Unlock()
	migrator, err := database.NewMigrator(pool)
	if err != nil {
		t.Fatalf("NewMigrator() error = %v", err)
	}
	defer migrator.Close()

	want := []string{"idempotency_keys", "ledger_entries", "transactions", "users", "wallets"}

	// Going up again after a full revert proves the down migrations are complete.
	for range 2 {
		if _, err := migrator.Up(ctx); err != nil {
			t.Fatalf("up: %v", err)
		}
		if got := tables(t, pool); !slices.Equal(got, want) {
			t.Fatalf("tables after up = %v, want %v", got, want)
		}
		if results, err := migrator.Up(ctx); err != nil || len(results) != 0 {
			t.Fatalf("second up = %v, %v; want nothing to do", results, err)
		}
		if _, err := migrator.DownTo(ctx, 0); err != nil {
			t.Fatalf("down: %v", err)
		}
		if got := tables(t, pool); len(got) != 0 {
			t.Fatalf("tables after down = %v, want none", got)
		}
	}
}
