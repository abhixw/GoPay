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

// ListByWalletID implements repository.TransactionRepository.
func (r *TransactionRepository) ListByWalletID(ctx context.Context, walletID string, limit, offset int) ([]models.Transaction, error) {
	// Each half reads only the newest rows from its own index. With a single
	// "from = $1 OR to = $1", PostgreSQL reads and sorts the whole history.
	// No row is in both halves, because a wallet cannot pay itself. id breaks
	// ties, so pages stay stable when timestamps are equal.
	const query = `
		SELECT id, type, status, from_wallet_id, to_wallet_id, amount, currency, created_at, updated_at
		FROM (
			(SELECT * FROM transactions WHERE from_wallet_id = $1
			 ORDER BY created_at DESC, id DESC LIMIT $2::bigint + $3::bigint)
			UNION ALL
			(SELECT * FROM transactions WHERE to_wallet_id = $1
			 ORDER BY created_at DESC, id DESC LIMIT $2::bigint + $3::bigint)
		) AS history
		ORDER BY created_at DESC, id DESC
		LIMIT $2 OFFSET $3`

	rows, err := r.db.Query(ctx, query, walletID, limit, offset)
	if err != nil {
		return nil, wrapError("list transactions by wallet", err)
	}
	txs, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (models.Transaction, error) {
		return scanTransaction(row)
	})
	return txs, wrapError("list transactions by wallet", err)
}

// UpdateStatus implements repository.TransactionRepository.
func (r *TransactionRepository) UpdateStatus(ctx context.Context, id string, status models.TransactionStatus) error {
	const query = `
		UPDATE transactions
		SET status = $2, updated_at = now()
		WHERE id = $1`

	tag, err := r.db.Exec(ctx, query, id, status)
	return requireRow("update transaction status", tag, err)
}

func scanTransaction(row pgx.Row) (models.Transaction, error) {
	var t models.Transaction
	err := row.Scan(&t.ID, &t.Type, &t.Status, &t.FromWalletID, &t.ToWalletID,
		&t.Amount, &t.Currency, &t.CreatedAt, &t.UpdatedAt)
	return t, err
}
