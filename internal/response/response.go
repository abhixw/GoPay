// Package response defines the single JSON shape used by every endpoint.
package response

import (
	"net/http"

	"github.com/gin-gonic/gin"
)

// Machine-readable error codes. Clients should branch on these, not on the
// human-readable message.
const (
	CodeNotFound         = "NOT_FOUND"
	CodeMethodNotAllowed = "METHOD_NOT_ALLOWED"
	CodeInternal         = "INTERNAL_ERROR"
)

// Body is the envelope around every response. Data is set on success and
// Error on failure, never both.
type Body struct {
	Success bool       `json:"success"`
	Data    any        `json:"data,omitempty"`
	Error   *ErrorBody `json:"error,omitempty"`
}

// ErrorBody describes a failure.
type ErrorBody struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

// OK sends 200 with data.
func OK(c *gin.Context, data any) {
	c.JSON(http.StatusOK, Body{Success: true, Data: data})
}

// Error sends a failure and stops any handlers that have not run yet.
func Error(c *gin.Context, status int, code, message string) {
	c.AbortWithStatusJSON(status, Body{Error: &ErrorBody{Code: code, Message: message}})
}

// NotFound sends 404.
func NotFound(c *gin.Context) {
	Error(c, http.StatusNotFound, CodeNotFound, "resource not found")
}

// MethodNotAllowed sends 405.
func MethodNotAllowed(c *gin.Context) {
	Error(c, http.StatusMethodNotAllowed, CodeMethodNotAllowed, "method not allowed")
}

// InternalError sends 500. The message is deliberately generic: log the real
// cause on the server and never expose it to clients.
func InternalError(c *gin.Context) {
	Error(c, http.StatusInternalServerError, CodeInternal, "internal server error")
}
