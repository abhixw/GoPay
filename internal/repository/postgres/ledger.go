package postgres

import (
	"context"

	"gopay/internal/models"
	"gopay/internal/repository"
)

var _ repository.LedgerRepository = (*LedgerRepository)(nil)

// LedgerRepository stores ledger entries in PostgreSQL.
type LedgerRepository struct {
	db DB
}

// NewLedgerRepository returns a LedgerRepository that uses db.
func NewLedgerRepository(db DB) *LedgerRepository {
	return &LedgerRepository{db: db}
}

// Create implements repository.LedgerRepository.
func (r *LedgerRepository) Create(ctx context.Context, entry *models.LedgerEntry) error {
	const query = `
		INSERT INTO ledger_entries (transaction_id, wallet_id, amount, balance_after)
		VALUES ($1, $2, $3, $4)
		RETURNING id, created_at`

	err := r.db.QueryRow(ctx, query, entry.TransactionID, entry.WalletID, entry.Amount, entry.BalanceAfter).
		Scan(&entry.ID, &entry.CreatedAt)
	return wrapError("create ledger entry", err)
}
