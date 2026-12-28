// Package routes maps URLs to handlers.
package routes

import (
	"fmt"
	"log/slog"
	"time"

	"github.com/gin-gonic/gin"

	"gopay/internal/handler"
	"gopay/internal/middleware"
	"gopay/internal/response"
)

const (
	// maxBodyBytes is plenty for JSON requests.
	maxBodyBytes = 1 << 20 // 1 MiB

	// requestTimeout is shorter than the server's write timeout, so a client
	// whose request takes too long still gets a response.
	requestTimeout = 10 * time.Second
)

// Handlers groups the handlers the router needs.
type Handlers struct {
	Health   *handler.HealthHandler
	Ready    *handler.ReadyHandler
	Status   *handler.StatusHandler
	Auth     *handler.AuthHandler
	User     *handler.UserHandler
	Wallet   *handler.WalletHandler
	Transfer *handler.TransferHandler
}

// New builds the router with global middleware and all routes registered.
func New(logger *slog.Logger, tokens middleware.TokenValidator, h Handlers) (*gin.Engine, error) {
	router := gin.New()

	// Gin trusts every proxy by default, which lets clients spoof their IP.
	if err := router.SetTrustedProxies(nil); err != nil {
		return nil, fmt.Errorf("set trusted proxies: %w", err)
	}

	// Order matters. Logger wraps Recovery, so it also logs the 500 that
	// Recovery produces. Middleware must be added before the routes.
	router.Use(
		middleware.Logger(logger),
		middleware.Recovery(logger),
		middleware.BodyLimit(maxBodyBytes),
		middleware.Timeout(requestTimeout),
	)

	// Without this, a wrong method on a known path returns 404, not 405.
	router.HandleMethodNotAllowed = true
	router.NoRoute(response.NotFound)
	router.NoMethod(response.MethodNotAllowed)

	router.GET("/health", h.Health.Get)
	router.GET("/ready", h.Ready.Get)

	v1 := router.Group("/api/v1")
	v1.GET("/status", h.Status.Get)
	v1.POST("/auth/register", h.Auth.Register)
	v1.POST("/auth/login", h.Auth.Login)

	// Everything in this group needs a valid access token.
	protected := v1.Group("", middleware.RequireAuth(tokens))
	protected.GET("/users/me", h.User.Me)
	protected.GET("/wallet", h.Wallet.Get)
	protected.GET("/wallet/balance", h.Wallet.Balance)
	protected.POST("/transfers", h.Transfer.Create)

	return router, nil
}
