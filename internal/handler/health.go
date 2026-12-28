// Package handler translates between HTTP and the service layer.
package handler

import (
	"github.com/gin-gonic/gin"

	"gopay/internal/response"
	"gopay/internal/service"
)

// HealthChecker is what HealthHandler needs from the service layer.
// *service.HealthService satisfies it implicitly.
type HealthChecker interface {
	Check() service.Health
}

// HealthHandler serves the health endpoint.
type HealthHandler struct {
	checker HealthChecker
}

// NewHealthHandler returns a HealthHandler that uses checker.
func NewHealthHandler(checker HealthChecker) *HealthHandler {
	return &HealthHandler{checker: checker}
}

// Get handles GET /health.
func (h *HealthHandler) Get(c *gin.Context) {
	response.OK(c, h.checker.Check())
}
