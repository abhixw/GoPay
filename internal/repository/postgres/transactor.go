package postgres

import (
	"context"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"gopay/internal/repository"
)

var _ repository.Transactor = (*Transactor)(nil)

// Transactor runs work inside PostgreSQL transactions.
type Transactor struct {
	pool *pgxpool.Pool
}

// NewTransactor returns a Transactor that uses pool.
func NewTransactor(pool *pgxpool.Pool) *Transactor {
	return &Transactor{pool: pool}
}

// WithinTx implements repository.Transactor.
func (t *Transactor) WithinTx(ctx context.Context, fn func(repository.Repositories) error) error {
	// BeginFunc commits if the function returns nil, otherwise rolls back.
	err := pgx.BeginFunc(ctx, t.pool, func(tx pgx.Tx) error {
		return fn(repository.Repositories{
			Users:        NewUserRepository(tx),
			Wallets:      NewWalletRepository(tx),
			Transactions: NewTransactionRepository(tx),
			Ledger:       NewLedgerRepository(tx),
			Idempotency:  NewIdempotencyRepository(tx),
		})
	})
	return wrapError("transaction", err)
}
