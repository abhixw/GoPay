package service

import (
	"context"
	"errors"
	"fmt"

	"gopay/internal/models"
	"gopay/internal/repository"
)

// UserService loads user profiles.
type UserService struct {
	users repository.UserRepository
}

// NewUserService returns a UserService that uses users.
func NewUserService(users repository.UserRepository) *UserService {
	return &UserService{users: users}
}

// Get returns the user with the given ID, or ErrUserNotFound.
func (s *UserService) Get(ctx context.Context, id string) (*models.User, error) {
	user, err := s.users.GetByID(ctx, id)
	if errors.Is(err, repository.ErrNotFound) {
		return nil, ErrUserNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("get user: %w", err)
	}
	return user, nil
}
