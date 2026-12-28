package postgres

import (
	"context"

	"gopay/internal/models"
	"gopay/internal/repository"
)

// Compile-time check that the interface is implemented.
var _ repository.UserRepository = (*UserRepository)(nil)

// UserRepository stores users in PostgreSQL.
type UserRepository struct {
	db DB
}

// NewUserRepository returns a UserRepository that uses db.
func NewUserRepository(db DB) *UserRepository {
	return &UserRepository{db: db}
}

// Create implements repository.UserRepository.
func (r *UserRepository) Create(ctx context.Context, user *models.User) error {
	// $1, $2 and $3 are parameters: values never become part of the SQL text,
	// which prevents SQL injection.
	const query = `
		INSERT INTO users (email, full_name, password_hash)
		VALUES ($1, $2, $3)
		RETURNING id, created_at, updated_at`

	err := r.db.QueryRow(ctx, query, user.Email, user.FullName, user.PasswordHash).
		Scan(&user.ID, &user.CreatedAt, &user.UpdatedAt)
	return wrapError("create user", err)
}

// GetByID implements repository.UserRepository.
func (r *UserRepository) GetByID(ctx context.Context, id string) (*models.User, error) {
	const query = `
		SELECT id, email, full_name, password_hash, created_at, updated_at
		FROM users
		WHERE id = $1`
	return r.getOne(ctx, "get user by id", query, id)
}

// GetByEmail implements repository.UserRepository.
func (r *UserRepository) GetByEmail(ctx context.Context, email string) (*models.User, error) {
	const query = `
		SELECT id, email, full_name, password_hash, created_at, updated_at
		FROM users
		WHERE lower(email) = lower($1)`
	return r.getOne(ctx, "get user by email", query, email)
}

func (r *UserRepository) getOne(ctx context.Context, op, query string, arg any) (*models.User, error) {
	var u models.User
	err := r.db.QueryRow(ctx, query, arg).
		Scan(&u.ID, &u.Email, &u.FullName, &u.PasswordHash, &u.CreatedAt, &u.UpdatedAt)
	if err != nil {
		return nil, wrapError(op, err)
	}
	return &u, nil
}
