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

	"gopay/internal/auth"
	"gopay/internal/config"
	"gopay/internal/database"
	"gopay/internal/handler"
	"gopay/internal/repository/postgres"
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

	// ctx is cancelled on Ctrl+C (SIGINT) or SIGTERM, which Cloud Run and
	// Kubernetes send before stopping a container.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	pool, err := database.Connect(ctx, cfg.Database)
	if err != nil {
		return err
	}
	defer pool.Close() // Runs after serve returns, once requests are done.
	logger.Info("database connected")

	// Dependency injection: build each layer and pass it to the next.
	users := postgres.NewUserRepository(pool)
	tokens := auth.NewTokenManager(cfg.Auth.JWTSecret, cfg.Auth.TokenTTL)
	transactor := postgres.NewTransactor(pool)
	authService, err := service.NewAuthService(users, transactor, tokens, service.PasswordCost)
	if err != nil {
		return fmt.Errorf("create auth service: %w", err)
	}

	router, err := routes.New(logger, tokens, routes.Handlers{
		Health:   handler.NewHealthHandler(service.NewHealthService(cfg.AppName, cfg.Env)),
		Status:   handler.NewStatusHandler(service.NewStatusService(cfg.AppName, cfg.Env, startedAt)),
		Auth:     handler.NewAuthHandler(authService),
		User:     handler.NewUserHandler(service.NewUserService(users)),
		Wallet:   handler.NewWalletHandler(service.NewWalletService(postgres.NewWalletRepository(pool))),
		Transfer: handler.NewTransferHandler(service.NewTransferService(transactor)),
	})
	if err != nil {
		return fmt.Errorf("build router: %w", err)
	}

	listener, err := net.Listen("tcp", ":"+cfg.Port)
	if err != nil {
		return fmt.Errorf("listen: %w", err)
	}

	return serve(ctx, logger, newServer(router), listener, cfg.ShutdownTimeout)
}
