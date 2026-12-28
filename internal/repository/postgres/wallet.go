package postgres

import (
	"context"

	"github.com/jackc/pgx/v5"

	"gopay/internal/models"
	"gopay/internal/repository"
)

var _ repository.WalletRepository = (*WalletRepository)(nil)

// WalletRepository stores wallets in PostgreSQL.
type WalletRepository struct {
	db DB
}

// NewWalletRepository returns a WalletRepository that uses db.
func NewWalletRepository(db DB) *WalletRepository {
	return &WalletRepository{db: db}
}

// Create implements repository.WalletRepository.
func (r *WalletRepository) Create(ctx context.Context, wallet *models.Wallet) error {
	const query = `
		INSERT INTO wallets (user_id, currency, balance)
		VALUES ($1, $2, $3)
		RETURNING id, created_at, updated_at`

	err := r.db.QueryRow(ctx, query, wallet.UserID, wallet.Currency, wallet.Balance).
		Scan(&wallet.ID, &wallet.CreatedAt, &wallet.UpdatedAt)
	return wrapError("create wallet", err)
}

// GetByID implements repository.WalletRepository.
func (r *WalletRepository) GetByID(ctx context.Context, id string) (*models.Wallet, error) {
	const query = `
		SELECT id, user_id, currency, balance, created_at, updated_at
		FROM wallets
		WHERE id = $1`

	wallet, err := scanWallet(r.db.QueryRow(ctx, query, id))
	if err != nil {
		return nil, wrapError("get wallet by id", err)
	}
	return &wallet, nil
}

// GetByUserID implements repository.WalletRepository.
func (r *WalletRepository) GetByUserID(ctx context.Context, userID, currency string) (*models.Wallet, error) {
	const query = `
		SELECT id, user_id, currency, balance, created_at, updated_at
		FROM wallets
		WHERE user_id = $1 AND currency = $2`

	wallet, err := scanWallet(r.db.QueryRow(ctx, query, userID, currency))
	if err != nil {
		return nil, wrapError("get wallet by user", err)
	}
	return &wallet, nil
}

// ListByUserID implements repository.WalletRepository.
func (r *WalletRepository) ListByUserID(ctx context.Context, userID string) ([]models.Wallet, error) {
	const query = `
		SELECT id, user_id, currency, balance, created_at, updated_at
		FROM wallets
		WHERE user_id = $1
		ORDER BY currency`

	rows, err := r.db.Query(ctx, query, userID)
	if err != nil {
		return nil, wrapError("list wallets by user", err)
	}
	// CollectRows closes rows, which returns the connection to the pool.
	wallets, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (models.Wallet, error) {
		return scanWallet(row)
	})
	return wallets, wrapError("list wallets by user", err)
}

func scanWallet(row pgx.Row) (models.Wallet, error) {
	var w models.Wallet
	err := row.Scan(&w.ID, &w.UserID, &w.Currency, &w.Balance, &w.CreatedAt, &w.UpdatedAt)
	return w, err
}
