package handler

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"reflect"

	"github.com/gin-gonic/gin"

	"gopay/internal/response"
	"gopay/internal/service"
)

// statusClientClosed is the usual non-standard code for a client that
// disconnected early. Only our logs see it.
const statusClientClosed = 499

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
	case errors.Is(err, service.ErrReceiverNotFound):
		response.Error(c, http.StatusNotFound, response.CodeReceiverNotFound, "receiver not found")
	case errors.Is(err, service.ErrSameWallet):
		response.Error(c, http.StatusBadRequest, response.CodeSameWallet, "you cannot transfer money to yourself")
	case errors.Is(err, service.ErrInsufficientBalance):
		response.Error(c, http.StatusUnprocessableEntity, response.CodeInsufficientBalance, "insufficient balance")
	case errors.Is(err, service.ErrIdempotencyKeyReused):
		response.Error(c, http.StatusUnprocessableEntity, response.CodeIdempotencyKeyReused, "this Idempotency-Key was already used for a different request")
	case errors.Is(err, context.Canceled):
		c.AbortWithStatus(statusClientClosed)
	case errors.Is(err, context.DeadlineExceeded):
		_ = c.Error(err)
		response.Error(c, http.StatusServiceUnavailable, response.CodeTimeout, "the request timed out; please try again")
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
	var wrongType *json.UnmarshalTypeError
	switch {
	case errors.As(err, &tooLarge):
		response.Error(c, http.StatusRequestEntityTooLarge, response.CodeTooLarge, "request body is too large")
	case errors.As(err, &wrongType) && wrongType.Field != "":
		want := "text"
		if wrongType.Type.Kind() == reflect.Int64 {
			want = "a whole number"
		}
		response.Error(c, http.StatusBadRequest, response.CodeValidation, wrongType.Field+" must be "+want)
	default:
		response.Error(c, http.StatusBadRequest, response.CodeInvalidRequest, "request body must be valid JSON")
	}
	return false
}
