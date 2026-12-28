package handler

import (
	"context"
	"errors"
	"time"

	"github.com/gin-gonic/gin"

	"gopay/internal/middleware"
	"gopay/internal/models"
	"gopay/internal/response"
	"gopay/internal/service"
)

// UserGetter is what UserHandler needs from the service layer.
type UserGetter interface {
	Get(ctx context.Context, id string) (*models.User, error)
}

// UserHandler serves user profiles.
type UserHandler struct {
	users UserGetter
}

// NewUserHandler returns a UserHandler that uses users.
func NewUserHandler(users UserGetter) *UserHandler {
	return &UserHandler{users: users}
}

// userResponse lists the fields clients may see. Keeping it separate from
// models.User means a new model field is never exposed by accident.
type userResponse struct {
	ID        string    `json:"id"`
	Email     string    `json:"email"`
	FullName  string    `json:"full_name"`
	CreatedAt time.Time `json:"created_at"`
}

func newUserResponse(u *models.User) userResponse {
	return userResponse{ID: u.ID, Email: u.Email, FullName: u.FullName, CreatedAt: u.CreatedAt.UTC()}
}

// Me handles GET /api/v1/users/me. The ID comes only from the verified token,
// so callers cannot ask for someone else's profile.
func (h *UserHandler) Me(c *gin.Context) {
	user, err := h.users.Get(c.Request.Context(), middleware.UserID(c))
	if errors.Is(err, service.ErrUserNotFound) {
		// The token is genuine, but its user has since been deleted.
		response.Unauthorized(c, response.CodeUnauthorized, "access token is invalid")
		return
	}
	if err != nil {
		writeError(c, err)
		return
	}
	response.OK(c, newUserResponse(user))
}
