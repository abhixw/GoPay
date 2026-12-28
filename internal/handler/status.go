package handler

import (
	"github.com/gin-gonic/gin"

	"gopay/internal/response"
	"gopay/internal/service"
)

// StatusReporter is what StatusHandler needs from the service layer.
type StatusReporter interface {
	Status() service.Status
}

// StatusHandler serves the status endpoint.
type StatusHandler struct {
	reporter StatusReporter
}

// NewStatusHandler returns a StatusHandler that uses reporter.
func NewStatusHandler(reporter StatusReporter) *StatusHandler {
	return &StatusHandler{reporter: reporter}
}

// Get handles GET /api/v1/status.
func (h *StatusHandler) Get(c *gin.Context) {
	response.OK(c, h.reporter.Status())
}
