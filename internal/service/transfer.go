package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"time"

	"gopay/internal/models"
	"gopay/internal/repository"
)

// transferTimeout limits how long a transfer may wait for locks. It is shorter
// than the server's write timeout, so the client still gets a response.
const transferTimeout = 10 * time.Second

// TransferRequest describes a transfer. SenderID must come from the verified
// access token, never from the request body.
type TransferRequest struct {
	IdempotencyKey string
	SenderID       string
	ReceiverEmail  string
	Amount         int64 // Minor units.
	Currency       string
}

// TransferService moves money between users.
type TransferService struct {
	tx     repository.Transactor
	cache  BalanceCache
	logger *slog.Logger
}

// NewTransferService returns a TransferService.
func NewTransferService(tx repository.Transactor, cache BalanceCache, logger *slog.Logger) *TransferService {
	return &TransferService{tx: tx, cache: cache, logger: logger}
}

// Transfer moves money from the sender to the receiver. The debit, the credit,
// the transaction, its ledger entries and the idempotency key are all saved, or
// none of them are.
//
// If the sender already completed this request with the same key, no money
// moves and Transfer returns the original transaction with replayed = true.
func (s *TransferService) Transfer(ctx context.Context, req TransferRequest) (transfer *models.Transaction, replayed bool, err error) {
	if err := validateIdempotencyKey(req.IdempotencyKey); err != nil {
		return nil, false, err
	}
	if req.Amount <= 0 {
		return nil, false, &ValidationError{Message: "amount must be greater than zero"}
	}
	if req.Currency != models.CurrencyINR {
		return nil, false, &ValidationError{Message: "currency must be " + models.CurrencyINR}
	}
	receiverEmail := normalizeEmail(req.ReceiverEmail)
	if receiverEmail == "" {
		return nil, false, &ValidationError{Message: "receiver_email is required"}
	}

	hash, err := hashTransfer(receiverEmail, req.Amount, req.Currency)
	if err != nil {
		return nil, false, err
	}

	ctx, cancel := context.WithTimeout(ctx, transferTimeout)
	defer cancel()

	var receiverID string
	err = s.tx.WithinTx(ctx, func(repos repository.Repositories) error {
		id, original, err := claimKey(ctx, repos, req.SenderID, req.IdempotencyKey, hash)
		if err != nil {
			return err
		}
		if original != nil {
			transfer, replayed = original, true
			receiverWallet, err := repos.Wallets.GetByID(ctx, *original.ToWalletID)
			if err != nil {
				return err
			}
			receiverID = receiverWallet.UserID
			return nil
		}

		p, err := findParties(ctx, repos, req.SenderID, receiverEmail, req.Currency)
		if err != nil {
			return err
		}
		receiverID = p.receiverID
		transfer, err = move(ctx, repos, id, p.senderWalletID, p.receiverWalletID, req.Amount, req.Currency)
		return err
	})

	// This runs before the client gets its answer, so it cannot read an old
	// balance afterwards. It also runs after errors, because a lost connection
	// during commit can hide a success, and after replays, because the
	// original request may have crashed before getting here.
	if receiverID != "" {
		if cacheErr := s.cache.Invalidate(ctx, req.SenderID, receiverID); cacheErr != nil {
			// The transfer itself is unaffected. Old balances may be shown
			// until they expire.
			s.logger.ErrorContext(ctx, "cached balances may be stale", slog.Any("error", cacheErr))
		}
	}
	if err != nil {
		return nil, false, fmt.Errorf("transfer: %w", err)
	}
	return transfer, replayed, nil
}

// parties identifies both sides of a transfer.
type parties struct {
	senderWalletID   string
	receiverWalletID string
	receiverID       string
}

// findParties returns only IDs. Balances read here would not be locked yet, so
// they could be out of date by the time they are used.
func findParties(ctx context.Context, repos repository.Repositories, senderID, receiverEmail, currency string) (parties, error) {
	receiver, err := repos.Users.GetByEmail(ctx, receiverEmail)
	if errors.Is(err, repository.ErrNotFound) {
		return parties{}, ErrReceiverNotFound
	}
	if err != nil {
		return parties{}, err
	}
	if receiver.ID == senderID {
		return parties{}, ErrSameWallet
	}

	senderWallet, err := repos.Wallets.GetByUserID(ctx, senderID, currency)
	if errors.Is(err, repository.ErrNotFound) {
		return parties{}, ErrWalletNotFound
	}
	if err != nil {
		return parties{}, err
	}
	receiverWallet, err := repos.Wallets.GetByUserID(ctx, receiver.ID, currency)
	if errors.Is(err, repository.ErrNotFound) {
		return parties{}, ErrReceiverNotFound
	}
	if err != nil {
		return parties{}, err
	}
	return parties{senderWalletID: senderWallet.ID, receiverWalletID: receiverWallet.ID, receiverID: receiver.ID}, nil
}

// move locks both wallets, checks the balance and records the transfer. It
// must run inside a transaction.
func move(ctx context.Context, repos repository.Repositories, id, fromID, toID string, amount int64, currency string) (*models.Transaction, error) {
	// From here until commit or rollback, no other transfer can change either
	// balance, so the check below stays true.
	wallets, err := repos.Wallets.LockByIDs(ctx, fromID, toID)
	if err != nil {
		return nil, err
	}
	if wallets[fromID].Balance < amount {
		return nil, ErrInsufficientBalance
	}
	if wallets[toID].Balance > math.MaxInt64-amount {
		return nil, &ValidationError{Message: "amount is too large"}
	}

	transfer := &models.Transaction{
		ID:           id,
		Type:         models.TransactionTransfer,
		Status:       models.StatusCompleted, // Becomes visible only on commit.
		FromWalletID: &fromID,
		ToWalletID:   &toID,
		Amount:       amount,
		Currency:     currency,
	}
	if err := repos.Transactions.Create(ctx, transfer); err != nil {
		return nil, err
	}
	if err := post(ctx, repos, transfer.ID, fromID, -amount); err != nil {
		return nil, fmt.Errorf("debit: %w", err)
	}
	if err := post(ctx, repos, transfer.ID, toID, amount); err != nil {
		return nil, fmt.Errorf("credit: %w", err)
	}
	return transfer, nil
}

// post changes one balance and writes the matching ledger entry.
func post(ctx context.Context, repos repository.Repositories, transactionID, walletID string, amount int64) error {
	balance, err := repos.Wallets.AddBalance(ctx, walletID, amount)
	if err != nil {
		return err
	}
	return repos.Ledger.Create(ctx, &models.LedgerEntry{
		TransactionID: transactionID,
		WalletID:      walletID,
		Amount:        amount,
		BalanceAfter:  balance,
	})
}
