package database

import (
	"context"
	"strings"
	"testing"
	"time"

	"gopay/internal/config"
)

func TestConnectErrors(t *testing.T) {
	tests := []struct {
		name, url, want string
	}{
		{"malformed URL", "postgres://user:s3cret@localhost:notaport/db", "parse DATABASE_URL"},
		{"unescaped % in password", "postgres://user:s3cret%zz@localhost/db", "parse DATABASE_URL"},
		{"space in password", "postgres://user:s3cret pass@localhost/db", "DATABASE"},
		{"bad setting", "postgres://user:s3cret@localhost/db?sslmode=nope", "parse DATABASE_URL"},
		// Nothing listens on port 1, so the connection is refused.
		{"unreachable server", "postgres://user:s3cret@127.0.0.1:1/db", "connect to database"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			pool, err := Connect(context.Background(), config.Database{
				URL: tt.url, MaxConns: 1, MaxConnLifetime: time.Minute, MaxConnIdleTime: time.Minute, ConnectTimeout: 2 * time.Second,
			})
			if err == nil {
				pool.Close()
				t.Fatal("Connect() succeeded, want an error")
			}
			if !strings.Contains(err.Error(), tt.want) {
				t.Errorf("error = %q, want it to mention %q", err, tt.want)
			}
			if strings.Contains(err.Error(), "s3cret") {
				t.Errorf("error leaks the password: %q", err)
			}
		})
	}
}
