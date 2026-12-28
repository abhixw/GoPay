package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"

	"gopay/internal/models"
	"gopay/internal/repository"
)

// BalanceCache is a fast copy of balances, for display only. Never use it to
// decide whether money can move.
type BalanceCache interface {
	// Get returns a version to pass to Set if the balance is not found.
	Get(ctx context.Context, userID string) (balance int64, version string, found bool, err error)
	// Set does nothing if the balance was invalidated after Get.
	Set(ctx context.Context, userID string, balance int64, version string) error
	Invalidate(ctx context.Context, userIDs ...string) error
}

// WalletService loads wallets.
type WalletService struct {
	wallets repository.WalletRepository
	cache   BalanceCache
	logger  *slog.Logger
}

// NewWalletService returns a WalletService.
func NewWalletService(wallets repository.WalletRepository, cache BalanceCache, logger *slog.Logger) *WalletService {
	return &WalletService{wallets: wallets, cache: cache, logger: logger}
}

// GetForUser returns the user's wallet, or ErrWalletNotFound. It looks wallets
// up by owner, never by wallet ID, so a caller cannot reach anyone else's.
func (s *WalletService) GetForUser(ctx context.Context, userID string) (*models.Wallet, error) {
	wallet, err := s.wallets.GetByUserID(ctx, userID, models.CurrencyINR)
	if errors.Is(err, repository.ErrNotFound) {
		return nil, ErrWalletNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("get wallet: %w", err)
	}
	return wallet, nil
}

// Balance returns the user's balance, from the cache if possible (the
// cache-aside pattern). If the cache fails, it uses only the database.
func (s *WalletService) Balance(ctx context.Context, userID string) (models.Money, error) {
	balance, version, found, cacheErr := s.cache.Get(ctx, userID)
	if cacheErr != nil {
		s.logger.WarnContext(ctx, "balance cache unavailable", slog.Any("error", cacheErr))
	}
	if found {
		return models.Money{Amount: balance, Currency: models.CurrencyINR}, nil
	}

	wallet, err := s.GetForUser(ctx, userID)
	if err != nil {
		return models.Money{}, err
	}
	if cacheErr == nil { // Do not wait for a broken cache a second time.
		if err := s.cache.Set(ctx, userID, wallet.Balance, version); err != nil {
			s.logger.WarnContext(ctx, "balance not cached", slog.Any("error", err))
		}
	}
	return models.Money{Amount: wallet.Balance, Currency: wallet.Currency}, nil
}
