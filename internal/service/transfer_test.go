package service

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"testing"

	"gopay/internal/models"
	"gopay/internal/repository"
)

// The rules of a transfer are tested against PostgreSQL in the tests package.
// These tests cover failures that are hard to cause with real servers.

type fakeCache struct {
	balance     int64
	found       bool
	err         error
	sets        int
	invalidated []string
}

func (f *fakeCache) Get(context.Context, string) (int64, string, bool, error) {
	return f.balance, "v1", f.found, f.err
}

func (f *fakeCache) Set(_ context.Context, _ string, balance int64, _ string) error {
	f.sets++
	f.balance = balance
	return f.err
}

func (f *fakeCache) Invalidate(_ context.Context, ids ...string) error {
	f.invalidated = append(f.invalidated, ids...)
	return f.err
}

type stubTransactions struct {
	repository.TransactionRepository
}

func (stubTransactions) Create(context.Context, *models.Transaction) error { return nil }

type stubLedger struct{}

func (stubLedger) Create(context.Context, *models.LedgerEntry) error { return nil }

type stubKeys struct {
	repository.IdempotencyRepository
}

func (stubKeys) Create(context.Context, *models.IdempotencyKey) error { return nil }

// commitFails runs the work, then reports that the commit failed.
type commitFails struct {
	fakeTx
	err error
}

func (c commitFails) WithinTx(ctx context.Context, fn func(repository.Repositories) error) error {
	if err := c.fakeTx.WithinTx(ctx, fn); err != nil {
		return err
	}
	return c.err
}

func newTransferFakes() fakeTx {
	return fakeTx{repository.Repositories{
		Users: &fakeUsers{byEmail: map[string]*models.User{"bob@example.com": {ID: "bob", Email: "bob@example.com"}}},
		Wallets: &fakeWallets{byUser: map[string]*models.Wallet{
			"asha": {ID: "w-asha", UserID: "asha", Currency: "INR", Balance: 1000},
			"bob":  {ID: "w-bob", UserID: "bob", Currency: "INR"},
		}},
		Transactions: stubTransactions{},
		Ledger:       stubLedger{},
		Idempotency:  stubKeys{},
	}}
}

var payBob = TransferRequest{IdempotencyKey: "k", SenderID: "asha", ReceiverEmail: "bob@example.com", Amount: 100, Currency: "INR"}

// If the connection drops during commit, the money may or may not have moved.
// The caller must get an error, and the cached balances must go.
func TestTransferWithUnknownCommitResult(t *testing.T) {
	lost := errors.New("connection lost")
	cache := &fakeCache{}
	s := NewTransferService(commitFails{newTransferFakes(), lost}, cache, slog.New(slog.DiscardHandler))

	transfer, _, err := s.Transfer(context.Background(), payBob)
	if !errors.Is(err, lost) || transfer != nil {
		t.Errorf("Transfer() = %+v, %v; want only the commit error", transfer, err)
	}
	if !slices.Equal(cache.invalidated, []string{"asha", "bob"}) {
		t.Errorf("invalidated %v, want both users", cache.invalidated)
	}
}

func TestTransferSucceedsWhenCacheFails(t *testing.T) {
	s := NewTransferService(newTransferFakes(), &fakeCache{err: errors.New("redis is down")}, slog.New(slog.DiscardHandler))
	transfer, _, err := s.Transfer(context.Background(), payBob)
	if err != nil || transfer == nil || transfer.Status != models.StatusCompleted {
		t.Errorf("Transfer() = %+v, %v; want success", transfer, err)
	}
}

func TestBalanceUsesCacheThenDatabase(t *testing.T) {
	down := errors.New("down")
	stored := map[string]*models.Wallet{"asha": {Currency: "INR", Balance: 1000}}
	tests := []struct {
		name     string
		cache    fakeCache
		db       fakeWallets
		want     int64
		wantErr  error
		wantSets int
	}{
		{"hit needs no database", fakeCache{found: true, balance: 700}, fakeWallets{err: down}, 700, nil, 0},
		{"miss fills the cache", fakeCache{}, fakeWallets{byUser: stored}, 1000, nil, 1},
		{"broken cache is not asked twice", fakeCache{err: down}, fakeWallets{byUser: stored}, 1000, nil, 0},
		{"both down", fakeCache{err: down}, fakeWallets{err: down}, 0, down, 0},
		{"no wallet is not cached", fakeCache{}, fakeWallets{}, 0, ErrWalletNotFound, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := NewWalletService(&tt.db, &tt.cache, slog.New(slog.DiscardHandler)).Balance(context.Background(), "asha")
			if got.Amount != tt.want || !errors.Is(err, tt.wantErr) || tt.cache.sets != tt.wantSets {
				t.Errorf("Balance() = %d, %v with %d cache writes; want %d, %v, %d", got.Amount, err, tt.cache.sets, tt.want, tt.wantErr, tt.wantSets)
			}
		})
	}
}
