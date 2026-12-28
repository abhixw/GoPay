package handler

import (
	"context"
	"time"

	"github.com/gin-gonic/gin"

	"gopay/internal/models"
	"gopay/internal/response"
)

// Authenticator is what AuthHandler needs from the service layer.
type Authenticator interface {
	Register(ctx context.Context, email, fullName, password string) (*models.User, error)
	Login(ctx context.Context, email, password string) (token string, ttl time.Duration, err error)
}

// AuthHandler serves registration and login.
type AuthHandler struct {
	auth Authenticator
}

// NewAuthHandler returns an AuthHandler that uses auth.
func NewAuthHandler(auth Authenticator) *AuthHandler {
	return &AuthHandler{auth: auth}
}

type registerRequest struct {
	Email    string `json:"email"`
	FullName string `json:"full_name"`
	Password string `json:"password"`
}

type loginRequest struct {
	Email    string `json:"email"`
	Password string `json:"password"`
}

type tokenResponse struct {
	AccessToken string `json:"access_token"`
	TokenType   string `json:"token_type"`
	ExpiresIn   int64  `json:"expires_in"` // Seconds.
}

// Register handles POST /api/v1/auth/register.
func (h *AuthHandler) Register(c *gin.Context) {
	var req registerRequest
	if !bindJSON(c, &req) {
		return
	}
	user, err := h.auth.Register(c.Request.Context(), req.Email, req.FullName, req.Password)
	if err != nil {
		writeError(c, err)
		return
	}
	response.Created(c, newUserResponse(user))
}

// Login handles POST /api/v1/auth/login.
func (h *AuthHandler) Login(c *gin.Context) {
	var req loginRequest
	if !bindJSON(c, &req) {
		return
	}
	token, ttl, err := h.auth.Login(c.Request.Context(), req.Email, req.Password)
	if err != nil {
		writeError(c, err)
		return
	}
	c.Header("Cache-Control", "no-store") // Never cache tokens.
	response.OK(c, tokenResponse{AccessToken: token, TokenType: "Bearer", ExpiresIn: int64(ttl.Seconds())})
}
