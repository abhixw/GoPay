package middleware

import (
	"errors"
	"strings"

	"github.com/gin-gonic/gin"

	"gopay/internal/auth"
	"gopay/internal/response"
)

const userIDKey = "gopay.user_id"

// TokenValidator checks an access token and returns its user ID.
type TokenValidator interface {
	Validate(token string) (userID string, err error)
}

// RequireAuth rejects requests without a valid "Authorization: Bearer <token>"
// header. Later handlers can read the caller's ID with UserID.
func RequireAuth(tokens TokenValidator) gin.HandlerFunc {
	return func(c *gin.Context) {
		scheme, token, _ := strings.Cut(c.GetHeader("Authorization"), " ")
		if !strings.EqualFold(scheme, "Bearer") || token == "" {
			response.Unauthorized(c, response.CodeUnauthorized, "a bearer access token is required")
			return
		}

		userID, err := tokens.Validate(token)
		if errors.Is(err, auth.ErrExpiredToken) {
			response.Unauthorized(c, response.CodeTokenExpired, "access token has expired")
			return
		}
		if err != nil {
			response.Unauthorized(c, response.CodeUnauthorized, "access token is invalid")
			return
		}

		c.Header("Cache-Control", "no-store") // The response is personal.
		c.Set(userIDKey, userID)
		c.Next()
	}
}

// UserID returns the ID of the authenticated caller. It is empty on routes
// that do not use RequireAuth.
func UserID(c *gin.Context) string {
	return c.GetString(userIDKey)
}
