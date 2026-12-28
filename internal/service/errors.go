package service

import "errors"

// Errors that callers are expected to handle.
var (
	ErrEmailTaken         = errors.New("email is already registered")
	ErrInvalidCredentials = errors.New("invalid email or password")
	ErrUserNotFound       = errors.New("user not found")
	ErrWalletNotFound     = errors.New("wallet not found")
)

// ValidationError reports input the user can correct. Its message is safe to
// show to them.
type ValidationError struct {
	Message string
}

func (e *ValidationError) Error() string { return e.Message }
