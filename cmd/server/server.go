package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"time"
)

// Timeouts stop slow or stalled clients from holding connections forever.
// Go's defaults are unlimited.
const (
	readHeaderTimeout = 5 * time.Second  // Receiving the request headers.
	readTimeout       = 10 * time.Second // Receiving the whole request.
	writeTimeout      = 15 * time.Second // Handling the request and sending the response.
	idleTimeout       = 60 * time.Second // Keeping an unused connection open.
)

func newServer(handler http.Handler) *http.Server {
	return &http.Server{
		Handler:           handler,
		ReadHeaderTimeout: readHeaderTimeout,
		ReadTimeout:       readTimeout,
		WriteTimeout:      writeTimeout,
		IdleTimeout:       idleTimeout,
	}
}

// serve handles requests until ctx is cancelled, then stops accepting new ones
// and waits up to shutdownTimeout for requests in progress to finish.
func serve(ctx context.Context, logger *slog.Logger, server *http.Server, listener net.Listener, shutdownTimeout time.Duration) error {
	// Serve blocks, so it runs in its own goroutine.
	serveErr := make(chan error, 1)
	go func() {
		serveErr <- server.Serve(listener)
	}()
	logger.Info("server started", slog.String("address", listener.Addr().String()))

	// Wait for whichever happens first: a server failure or cancellation.
	select {
	case err := <-serveErr:
		return fmt.Errorf("serve: %w", err)
	case <-ctx.Done():
		logger.Info("shutting down")
	}

	// ctx is already cancelled, so the shutdown deadline needs a new context.
	shutdownCtx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
	defer cancel()

	if err := server.Shutdown(shutdownCtx); err != nil {
		return fmt.Errorf("shutdown: %w", err)
	}
	if err := <-serveErr; !errors.Is(err, http.ErrServerClosed) {
		return fmt.Errorf("serve: %w", err)
	}
	logger.Info("server stopped")
	return nil
}
