package postgres

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	"gopay/internal/models"
	"gopay/internal/repository"
)

var _ repository.IdempotencyRepository = (*IdempotencyRepository)(nil)

// IdempotencyRepository stores idempotency keys in PostgreSQL.
type IdempotencyRepository struct {
	db DB
}

// NewIdempotencyRepository returns an IdempotencyRepository that uses db.
func NewIdempotencyRepository(db DB) *IdempotencyRepository {
	return &IdempotencyRepository{db: db}
}

// Create implements repository.IdempotencyRepository.
func (r *IdempotencyRepository) Create(ctx context.Context, key *models.IdempotencyKey) error {
	// DO NOTHING returns no row on a conflict. A plain unique violation would
	// abort the whole database transaction, and nothing more could run in it.
	const query = `
		INSERT INTO idempotency_keys (user_id, key, request_hash, expires_at)
		VALUES ($1, $2, $3, $4)
		ON CONFLICT (user_id, key) DO NOTHING
		RETURNING transaction_id, created_at`

	err := r.db.QueryRow(ctx, query, key.UserID, key.Key, key.RequestHash, key.ExpiresAt).
		Scan(&key.TransactionID, &key.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return fmt.Errorf("create idempotency key: %w", repository.ErrAlreadyExists)
	}
	return wrapError("create idempotency key", err)
}

// Get implements repository.IdempotencyRepository.
func (r *IdempotencyRepository) Get(ctx context.Context, userID, key string) (*models.IdempotencyKey, error) {
	const query = `
		SELECT user_id, key, request_hash, transaction_id, created_at, expires_at
		FROM idempotency_keys
		WHERE user_id = $1 AND key = $2`

	var k models.IdempotencyKey
	err := r.db.QueryRow(ctx, query, userID, key).
		Scan(&k.UserID, &k.Key, &k.RequestHash, &k.TransactionID, &k.CreatedAt, &k.ExpiresAt)
	if err != nil {
		return nil, wrapError("get idempotency key", err)
	}
	return &k, nil
}

// DeleteExpired implements repository.IdempotencyRepository.
func (r *IdempotencyRepository) DeleteExpired(ctx context.Context) (int64, error) {
	tag, err := r.db.Exec(ctx, `DELETE FROM idempotency_keys WHERE expires_at <= now()`)
	return tag.RowsAffected(), wrapError("delete expired idempotency keys", err)
}
