package service

import "errors"

// Errors that callers are expected to handle.
var (
	ErrEmailTaken           = errors.New("email is already registered")
	ErrInvalidCredentials   = errors.New("invalid email or password")
	ErrUserNotFound         = errors.New("user not found")
	ErrWalletNotFound       = errors.New("wallet not found")
	ErrReceiverNotFound     = errors.New("receiver not found")
	ErrSameWallet           = errors.New("sender and receiver are the same")
	ErrInsufficientBalance  = errors.New("insufficient balance")
	ErrIdempotencyKeyReused = errors.New("idempotency key was used for a different request")
)

// ValidationError reports input the user can correct. Its message is safe to
// show to them.
type ValidationError struct {
	Message string
}

func (e *ValidationError) Error() string { return e.Message }
