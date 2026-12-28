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
	"gopay/internal/cache"
	"gopay/internal/config"
	"gopay/internal/database"
	"gopay/internal/handler"
	"gopay/internal/repository/postgres"
	"gopay/internal/routes"
	"gopay/internal/service"
)

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))

	// ctx is cancelled on Ctrl+C (SIGINT) or SIGTERM, which Cloud Run and
	// Kubernetes send before stopping a container.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if len(os.Args) > 1 && os.Args[1] == "healthcheck" {
		if err := healthcheck(ctx); err != nil {
			fmt.Fprintln(os.Stderr, "healthcheck:", err)
			os.Exit(1)
		}
		return
	}

	// main only reports failure; run does the work and returns errors, so
	// its deferred cleanup always executes (os.Exit skips defers).
	if err := run(ctx, logger); err != nil {
		logger.Error("server failed", slog.Any("error", err))
		os.Exit(1)
	}
}

func run(ctx context.Context, logger *slog.Logger) error {
	startedAt := time.Now()

	cfg, err := config.Load()
	if err != nil {
		return fmt.Errorf("load config: %w", err)
	}

	if cfg.IsProduction() {
		gin.SetMode(gin.ReleaseMode)
	}

	pool, err := database.Connect(ctx, cfg.Database)
	if err != nil {
		return err
	}
	defer pool.Close() // Runs after serve returns, once requests are done.
	logger.Info("database connected")

	balances, closeCache, err := newBalanceCache(ctx, logger, cfg.Redis)
	if err != nil {
		return err
	}
	defer closeCache()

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
		Ready:    handler.NewReadyHandler(pool),
		Status:   handler.NewStatusHandler(service.NewStatusService(cfg.AppName, cfg.Env, startedAt)),
		Auth:     handler.NewAuthHandler(authService),
		User:     handler.NewUserHandler(service.NewUserService(users)),
		Wallet:   handler.NewWalletHandler(service.NewWalletService(postgres.NewWalletRepository(pool), balances, logger)),
		Transfer: handler.NewTransferHandler(service.NewTransferService(transactor, balances, logger)),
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

// newBalanceCache returns the cache and a function that closes it. A wrong URL
// is an error, but an unreachable Redis is not: the cache is optional.
func newBalanceCache(ctx context.Context, logger *slog.Logger, cfg config.Redis) (service.BalanceCache, func(), error) {
	if cfg.URL == "" {
		logger.Info("balance cache disabled: REDIS_URL is not set")
		return cache.Disabled{}, func() {}, nil
	}

	client, err := cache.Connect(cfg.URL)
	if err != nil {
		return nil, nil, err
	}
	if err := client.Ping(ctx).Err(); err != nil {
		logger.Warn("redis is unreachable; continuing without cached balances", slog.Any("error", err))
	} else {
		logger.Info("redis connected")
	}
	return cache.NewBalanceCache(client, cfg.BalanceTTL), func() { _ = client.Close() }, nil
}
