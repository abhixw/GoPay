package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"gopay/internal/models"
	"gopay/internal/repository"
)

const (
	maxIdempotencyKeyBytes = 255
	// idempotencyKeyTTL is how long a key is guaranteed to be remembered.
	idempotencyKeyTTL = 24 * time.Hour
)

func validateIdempotencyKey(key string) error {
	valid := key != "" && len(key) <= maxIdempotencyKeyBytes
	for i := range len(key) {
		if key[i] <= ' ' || key[i] > '~' { // Visible ASCII only.
			valid = false
		}
	}
	if !valid {
		return &ValidationError{Message: fmt.Sprintf("Idempotency-Key header is required: 1 to %d visible ASCII characters without spaces", maxIdempotencyKeyBytes)}
	}
	return nil
}

// hashTransfer identifies what a request asks for. It uses the validated
// values, so differences in JSON formatting or email case do not matter.
func hashTransfer(receiverEmail string, amount int64, currency string) (string, error) {
	data, err := json.Marshal([]any{"transfer", receiverEmail, amount, currency})
	if err != nil {
		return "", fmt.Errorf("encode request: %w", err)
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:]), nil
}

// claimKey reserves key for this request. If an earlier request already used
// it, claimKey returns that request's transaction as original. Otherwise
// original is nil and the caller must create a transaction with the claimed ID.
//
// If another request holding the same key is still running, the insert waits
// for it to commit or roll back.
func claimKey(ctx context.Context, repos repository.Repositories, userID, key, hash string) (claimedID string, original *models.Transaction, err error) {
	record := &models.IdempotencyKey{UserID: userID, Key: key, RequestHash: hash, ExpiresAt: time.Now().Add(idempotencyKeyTTL)}
	err = repos.Idempotency.Create(ctx, record)
	if err == nil {
		return record.TransactionID, nil, nil
	}
	if !errors.Is(err, repository.ErrAlreadyExists) {
		return "", nil, err
	}

	existing, err := repos.Idempotency.Get(ctx, userID, key)
	if err != nil {
		return "", nil, err
	}
	if existing.RequestHash != hash {
		return "", nil, ErrIdempotencyKeyReused
	}
	original, err = repos.Transactions.GetByID(ctx, existing.TransactionID)
	return "", original, err
}
