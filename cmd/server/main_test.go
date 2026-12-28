package main

import (
	"context"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"gopay/internal/config"
)

// TestRun starts the whole application the way main does, to catch mistakes in
// configuration and wiring.
func TestRun(t *testing.T) {
	databaseURL := os.Getenv("TEST_DATABASE_URL")
	if databaseURL == "" {
		t.Skip("TEST_DATABASE_URL is not set")
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0") // Find a free port.
	if err != nil {
		t.Fatal(err)
	}
	_, port, _ := net.SplitHostPort(listener.Addr().String())
	_ = listener.Close()

	t.Setenv("APP_ENV", "production")
	t.Setenv("DATABASE_URL", databaseURL)
	t.Setenv("JWT_SECRET", strings.Repeat("s", 32))
	t.Setenv("REDIS_URL", "redis://127.0.0.1:1") // Unreachable: must not matter.
	t.Setenv("PORT", port)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- run(ctx, slog.New(slog.DiscardHandler)) }()

	get := func(path string) (int, string) {
		client := http.Client{Timeout: 2 * time.Second}
		for range 100 {
			resp, err := client.Get("http://127.0.0.1:" + port + path)
			if err != nil {
				time.Sleep(50 * time.Millisecond) // Still starting.
				continue
			}
			body, _ := io.ReadAll(resp.Body)
			_ = resp.Body.Close()
			return resp.StatusCode, string(body)
		}
		return 0, "server did not start"
	}
	for path, want := range map[string]int{"/health": 200, "/ready": 200, "/api/v1/status": 200, "/api/v1/wallet": 401} {
		if status, body := get(path); status != want {
			t.Errorf("GET %s = %d %s, want %d", path, status, body, want)
		}
	}

	if err := healthcheck(ctx); err != nil {
		t.Errorf("healthcheck() error = %v", err)
	}

	cancel()
	if err := wait(t, "run", done); err != nil {
		t.Errorf("run() error = %v, want a clean shutdown", err)
	}
	if healthcheck(context.Background()) == nil {
		t.Error("healthcheck() passed after the server stopped")
	}
}

func TestNewBalanceCacheRejectsBadURL(t *testing.T) {
	_, _, err := newBalanceCache(context.Background(), slog.New(slog.DiscardHandler), config.Redis{URL: "localhost:6379", BalanceTTL: time.Second})
	if err == nil {
		t.Error("a malformed REDIS_URL was accepted")
	}
}
