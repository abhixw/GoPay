package middleware

import (
	"log/slog"
	"runtime/debug"

	"github.com/gin-gonic/gin"

	"gopay/internal/response"
)

// Recovery turns a panic in a handler into a 500 response, so one bad request
// cannot crash the server. The panic is logged but never sent to the client.
func Recovery(logger *slog.Logger) gin.HandlerFunc {
	// A nil writer turns off Gin's own panic log; we write a structured one.
	return gin.CustomRecoveryWithWriter(nil, func(c *gin.Context, recovered any) {
		logger.ErrorContext(c.Request.Context(), "panic recovered",
			slog.Any("panic", recovered),
			slog.String("method", c.Request.Method),
			slog.String("path", c.Request.URL.Path),
			slog.String("stack", string(debug.Stack())),
		)

		// Once a response has started, its status can no longer change.
		if c.Writer.Written() {
			c.Abort()
			return
		}
		response.InternalError(c)
	})
}
