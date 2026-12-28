package main

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"testing"
	"time"
)

// startSlowServer runs serve with a handler that blocks until release is
// closed, and returns once a request is in progress.
func startSlowServer(t *testing.T, shutdownTimeout time.Duration, release <-chan struct{}) (cancel context.CancelFunc, served, requested <-chan error) {
	t.Helper()

	listener, err := net.Listen("tcp", "127.0.0.1:0") // Port 0 picks a free port.
	if err != nil {
		t.Fatalf("listen: %v", err)
	}

	started := make(chan struct{})
	server := newServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		close(started)
		<-release
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(func() { _ = server.Close() })

	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)

	servedCh := make(chan error, 1)
	go func() {
		servedCh <- serve(ctx, slog.New(slog.DiscardHandler), server, listener, shutdownTimeout)
	}()

	requestedCh := make(chan error, 1)
	go func() {
		client := &http.Client{Timeout: 5 * time.Second}
		resp, err := client.Get("http://" + listener.Addr().String())
		if err == nil {
			_, _ = io.Copy(io.Discard, resp.Body)
			_ = resp.Body.Close()
			if resp.StatusCode != http.StatusOK {
				err = errors.New(resp.Status)
			}
		}
		requestedCh <- err
	}()

	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("request never reached the handler")
	}
	return cancel, servedCh, requestedCh
}

func wait(t *testing.T, what string, ch <-chan error) error {
	t.Helper()
	select {
	case err := <-ch:
		return err
	case <-time.After(5 * time.Second):
		t.Fatalf("timed out waiting for %s", what)
		return nil
	}
}

func TestServeFinishesActiveRequestOnShutdown(t *testing.T) {
	release := make(chan struct{})
	cancel, served, requested := startSlowServer(t, 5*time.Second, release)

	cancel()
	select {
	case err := <-served:
		t.Fatalf("serve returned before the active request finished: %v", err)
	case <-time.After(100 * time.Millisecond):
	}

	close(release)
	if err := wait(t, "request", requested); err != nil {
		t.Errorf("active request failed: %v", err)
	}
	if err := wait(t, "serve", served); err != nil {
		t.Errorf("serve() error = %v, want nil", err)
	}
}

func TestServeGivesUpAfterShutdownTimeout(t *testing.T) {
	release := make(chan struct{})
	defer close(release)
	cancel, served, _ := startSlowServer(t, 50*time.Millisecond, release)

	cancel()
	if err := wait(t, "serve", served); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("serve() error = %v, want context.DeadlineExceeded", err)
	}
}

func TestNewServerSetsTimeouts(t *testing.T) {
	s := newServer(http.NotFoundHandler())
	if s.ReadHeaderTimeout <= 0 || s.ReadTimeout <= 0 || s.WriteTimeout <= 0 || s.IdleTimeout <= 0 {
		t.Errorf("every timeout must be set, got %v %v %v %v", s.ReadHeaderTimeout, s.ReadTimeout, s.WriteTimeout, s.IdleTimeout)
	}
}
