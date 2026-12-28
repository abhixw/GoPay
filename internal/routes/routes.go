// Package routes maps URLs to handlers.
package routes

import (
	"fmt"
	"log/slog"

	"github.com/gin-gonic/gin"

	"gopay/internal/handler"
	"gopay/internal/middleware"
	"gopay/internal/response"
)

// Handlers groups the handlers the router needs.
type Handlers struct {
	Health *handler.HealthHandler
	Status *handler.StatusHandler
}

// New builds the router with global middleware and all routes registered.
func New(logger *slog.Logger, h Handlers) (*gin.Engine, error) {
	router := gin.New()

	// Gin trusts every proxy by default, which lets clients spoof their IP.
	if err := router.SetTrustedProxies(nil); err != nil {
		return nil, fmt.Errorf("set trusted proxies: %w", err)
	}

	// Order matters. Logger wraps Recovery, so it also logs the 500 that
	// Recovery produces. Middleware must be added before the routes.
	router.Use(middleware.Logger(logger), middleware.Recovery(logger))

	// Without this, a wrong method on a known path returns 404, not 405.
	router.HandleMethodNotAllowed = true
	router.NoRoute(response.NotFound)
	router.NoMethod(response.MethodNotAllowed)

	router.GET("/health", h.Health.Get)

	v1 := router.Group("/api/v1")
	v1.GET("/status", h.Status.Get)

	return router, nil
}
