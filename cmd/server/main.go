// Command server starts the GoPay HTTP API.
package main

import (
	"context"
	"fmt"
	"log/slog"
	"net"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/gin-gonic/gin"

	"gopay/internal/config"
	"gopay/internal/handler"
	"gopay/internal/routes"
	"gopay/internal/service"
)

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))

	// main only reports failure; run does the work and returns errors, so
	// its deferred cleanup always executes (os.Exit skips defers).
	if err := run(logger); err != nil {
		logger.Error("server failed", slog.Any("error", err))
		os.Exit(1)
	}
}

func run(logger *slog.Logger) error {
	startedAt := time.Now()

	cfg, err := config.Load()
	if err != nil {
		return fmt.Errorf("load config: %w", err)
	}

	if cfg.IsProduction() {
		gin.SetMode(gin.ReleaseMode)
	}

	// Dependency injection: build each layer and pass it to the next.
	router, err := routes.New(logger, routes.Handlers{
		Health: handler.NewHealthHandler(service.NewHealthService(cfg.AppName, cfg.Env)),
		Status: handler.NewStatusHandler(service.NewStatusService(cfg.AppName, cfg.Env, startedAt)),
	})
	if err != nil {
		return fmt.Errorf("build router: %w", err)
	}

	// ctx is cancelled on Ctrl+C (SIGINT) or SIGTERM, which Cloud Run and
	// Kubernetes send before stopping a container.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	listener, err := net.Listen("tcp", ":"+cfg.Port)
	if err != nil {
		return fmt.Errorf("listen: %w", err)
	}

	return serve(ctx, logger, newServer(router), listener, cfg.ShutdownTimeout)
}
