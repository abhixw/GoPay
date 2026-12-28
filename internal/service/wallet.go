package service

import (
	"context"
	"errors"
	"fmt"

	"gopay/internal/models"
	"gopay/internal/repository"
)

// WalletService loads wallets.
type WalletService struct {
	wallets repository.WalletRepository
}

// NewWalletService returns a WalletService that uses wallets.
func NewWalletService(wallets repository.WalletRepository) *WalletService {
	return &WalletService{wallets: wallets}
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
