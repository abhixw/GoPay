package handler

import (
	"context"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"

	"gopay/internal/response"
)

// readyTimeout is shorter than the time health checkers usually wait.
const readyTimeout = 2 * time.Second

// Pinger checks that a dependency is reachable. *pgxpool.Pool satisfies it.
type Pinger interface {
	Ping(ctx context.Context) error
}

// ReadyHandler reports whether the application can serve requests.
type ReadyHandler struct {
	database Pinger
}

// NewReadyHandler returns a ReadyHandler that checks database.
func NewReadyHandler(database Pinger) *ReadyHandler {
	return &ReadyHandler{database: database}
}

// Get handles GET /ready. Unlike /health, it fails while the database is down.
// Use it to decide whether to send traffic here, not whether to restart:
// restarting the application does not repair the database. Redis is not
// checked, because the application works without it.
func (h *ReadyHandler) Get(c *gin.Context) {
	ctx, cancel := context.WithTimeout(c.Request.Context(), readyTimeout)
	defer cancel()

	if err := h.database.Ping(ctx); err != nil {
		_ = c.Error(err)
		response.Error(c, http.StatusServiceUnavailable, response.CodeNotReady, "database is unavailable")
		return
	}
	response.OK(c, gin.H{"status": "ready"})
}
