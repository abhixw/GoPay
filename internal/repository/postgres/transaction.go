package postgres

import (
	"context"

	"github.com/jackc/pgx/v5"

	"gopay/internal/models"
	"gopay/internal/repository"
)

var _ repository.TransactionRepository = (*TransactionRepository)(nil)

// TransactionRepository stores transactions in PostgreSQL.
type TransactionRepository struct {
	db DB
}

// NewTransactionRepository returns a TransactionRepository that uses db.
func NewTransactionRepository(db DB) *TransactionRepository {
	return &TransactionRepository{db: db}
}

// Create implements repository.TransactionRepository.
func (r *TransactionRepository) Create(ctx context.Context, tx *models.Transaction) error {
	if tx.Status == "" {
		tx.Status = models.StatusPending
	}
	const query = `
		INSERT INTO transactions (id, type, status, from_wallet_id, to_wallet_id, amount, currency)
		VALUES (COALESCE(NULLIF($1, '')::uuid, gen_random_uuid()), $2, $3, $4, $5, $6, $7)
		RETURNING id, created_at, updated_at`

	err := r.db.QueryRow(ctx, query, tx.ID, tx.Type, tx.Status, tx.FromWalletID, tx.ToWalletID, tx.Amount, tx.Currency).
		Scan(&tx.ID, &tx.CreatedAt, &tx.UpdatedAt)
	return wrapError("create transaction", err)
}

// GetByID implements repository.TransactionRepository.
func (r *TransactionRepository) GetByID(ctx context.Context, id string) (*models.Transaction, error) {
	const query = `
		SELECT id, type, status, from_wallet_id, to_wallet_id, amount, currency, created_at, updated_at
		FROM transactions
		WHERE id = $1`

	tx, err := scanTransaction(r.db.QueryRow(ctx, query, id))
	if err != nil {
		return nil, wrapError("get transaction by id", err)
	}
	return &tx, nil
}

func scanTransaction(row pgx.Row) (models.Transaction, error) {
	var t models.Transaction
	err := row.Scan(&t.ID, &t.Type, &t.Status, &t.FromWalletID, &t.ToWalletID,
		&t.Amount, &t.Currency, &t.CreatedAt, &t.UpdatedAt)
	return t, err
}
