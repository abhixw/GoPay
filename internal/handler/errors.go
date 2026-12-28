package handler

import (
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"

	"gopay/internal/response"
	"gopay/internal/service"
)

// writeError turns a service error into an HTTP response. Unexpected errors
// become a generic 500, and c.Error passes the cause to the request log.
func writeError(c *gin.Context, err error) {
	var invalid *service.ValidationError
	switch {
	case errors.As(err, &invalid):
		response.Error(c, http.StatusBadRequest, response.CodeValidation, invalid.Message)
	case errors.Is(err, service.ErrEmailTaken):
		response.Error(c, http.StatusConflict, response.CodeEmailTaken, "email is already registered")
	case errors.Is(err, service.ErrInvalidCredentials):
		response.Unauthorized(c, response.CodeInvalidCredentials, "invalid email or password")
	case errors.Is(err, service.ErrWalletNotFound):
		response.Error(c, http.StatusNotFound, response.CodeWalletNotFound, "wallet not found")
	default:
		_ = c.Error(err)
		response.InternalError(c)
	}
}

// bindJSON decodes the request body into dst. If it fails, it writes the
// response and returns false.
func bindJSON(c *gin.Context, dst any) bool {
	err := c.ShouldBindJSON(dst)
	if err == nil {
		return true
	}
	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) {
		response.Error(c, http.StatusRequestEntityTooLarge, response.CodeTooLarge, "request body is too large")
	} else {
		response.Error(c, http.StatusBadRequest, response.CodeInvalidRequest, "request body must be valid JSON")
	}
	return false
}
