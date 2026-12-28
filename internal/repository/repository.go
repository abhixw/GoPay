// Package repository defines how the application stores and loads data,
// without saying which database is used.
package repository

import (
	"context"
	"errors"

	"gopay/internal/models"
)

// Errors returned by every implementation. Check them with errors.Is.
var (
	ErrNotFound         = errors.New("not found")
	ErrAlreadyExists    = errors.New("already exists")
	ErrInvalidReference = errors.New("referenced record does not exist")
	ErrInvalidData      = errors.New("data violates a database rule")
)

// Repositories groups repositories that share one database transaction.
type Repositories struct {
	Users        UserRepository
	Wallets      WalletRepository
	Transactions TransactionRepository
	Ledger       LedgerRepository
	Idempotency  IdempotencyRepository
}

// Transactor makes several repository calls succeed or fail together.
type Transactor interface {
	// WithinTx commits if fn returns nil. Otherwise it undoes everything fn
	// did and returns fn's error. fn must use only the repositories it is given.
	WithinTx(ctx context.Context, fn func(Repositories) error) error
}

// UserRepository stores users.
type UserRepository interface {
	// Create inserts user and fills in its ID and timestamps.
	Create(ctx context.Context, user *models.User) error
	GetByID(ctx context.Context, id string) (*models.User, error)
	// GetByEmail ignores case.
	GetByEmail(ctx context.Context, email string) (*models.User, error)
}

// WalletRepository stores wallets.
type WalletRepository interface {
	// Create inserts wallet and fills in its ID and timestamps.
	Create(ctx context.Context, wallet *models.Wallet) error
	GetByID(ctx context.Context, id string) (*models.Wallet, error)
	// GetByUserID returns the user's wallet in one currency.
	GetByUserID(ctx context.Context, userID, currency string) (*models.Wallet, error)
	ListByUserID(ctx context.Context, userID string) ([]models.Wallet, error)
	// LockByIDs returns the wallets by ID and stops others from changing them
	// until the surrounding transaction ends. Lock every wallet you need in
	// one call: separate calls can deadlock.
	LockByIDs(ctx context.Context, ids ...string) (map[string]models.Wallet, error)
	// AddBalance adds delta, which may be negative, and returns the new
	// balance. It returns ErrInvalidData if that would be below zero.
	AddBalance(ctx context.Context, id string, delta int64) (int64, error)
}

// TransactionRepository stores transactions. It only records them; it never
// changes wallet balances.
type TransactionRepository interface {
	// Create inserts tx and fills in its ID and timestamps. An empty Status
	// means pending, and an empty ID means a new random one.
	Create(ctx context.Context, tx *models.Transaction) error
	GetByID(ctx context.Context, id string) (*models.Transaction, error)
	// ListByWalletID returns money in and out of a wallet, newest first.
	ListByWalletID(ctx context.Context, walletID string, limit, offset int) ([]models.Transaction, error)
	UpdateStatus(ctx context.Context, id string, status models.TransactionStatus) error
}

// LedgerRepository records balance changes. Entries can never be changed.
type LedgerRepository interface {
	// Create inserts entry and fills in its ID and timestamp.
	Create(ctx context.Context, entry *models.LedgerEntry) error
}

// IdempotencyRepository stores idempotency keys.
type IdempotencyRepository interface {
	// Create claims a key and fills in the TransactionID to use. It must run
	// in the same database transaction that creates that transaction.
	//
	// It returns ErrAlreadyExists if the user already has the key, even if it
	// has expired but not been deleted yet. If another database transaction is
	// claiming the same key, Create waits for it to finish.
	Create(ctx context.Context, key *models.IdempotencyKey) error
	Get(ctx context.Context, userID, key string) (*models.IdempotencyKey, error)
	// DeleteExpired removes expired keys and returns how many there were.
	DeleteExpired(ctx context.Context) (int64, error)
}
