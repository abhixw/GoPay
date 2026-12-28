package tests

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"gopay/internal/models"
	"gopay/internal/repository"
	"gopay/internal/repository/postgres"
)

const missingID = "00000000-0000-0000-0000-000000000000"

func wantErr(t *testing.T, what string, got, want error) {
	t.Helper()
	if !errors.Is(got, want) {
		t.Errorf("%s: error = %v, want %v", what, got, want)
	}
}

func createUser(t *testing.T, db postgres.DB, email string) *models.User {
	t.Helper()
	user := &models.User{Email: email, FullName: "Test User", PasswordHash: "hash"}
	if err := postgres.NewUserRepository(db).Create(context.Background(), user); err != nil {
		t.Fatalf("create user: %v", err)
	}
	return user
}

func createWallet(t *testing.T, db postgres.DB, userID, currency string) *models.Wallet {
	t.Helper()
	wallet := &models.Wallet{UserID: userID, Currency: currency}
	if err := postgres.NewWalletRepository(db).Create(context.Background(), wallet); err != nil {
		t.Fatalf("create wallet: %v", err)
	}
	return wallet
}

func TestUserRepository(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := newDB(t)
	repo := postgres.NewUserRepository(db)
	user := createUser(t, db, "Asha@example.com")

	got, err := repo.GetByID(ctx, user.ID)
	if err != nil || *got != *user {
		t.Errorf("GetByID() = %+v, %v; want %+v", got, err, user)
	}
	got, err = repo.GetByEmail(ctx, "asha@EXAMPLE.com")
	if err != nil || got.ID != user.ID {
		t.Errorf("GetByEmail() = %+v, %v; want ID %s", got, err, user.ID)
	}

	_, err = repo.GetByID(ctx, missingID)
	wantErr(t, "missing ID", err, repository.ErrNotFound)
	_, err = repo.GetByEmail(ctx, "nobody@example.com")
	wantErr(t, "missing email", err, repository.ErrNotFound)
	wantErr(t, "duplicate email", repo.Create(ctx, &models.User{Email: "ASHA@example.com", FullName: "Copy", PasswordHash: "hash"}), repository.ErrAlreadyExists)
	wantErr(t, "no password hash", repo.Create(ctx, &models.User{Email: "c@example.com", FullName: "C"}), repository.ErrInvalidData)
	wantErr(t, "empty email", repo.Create(ctx, &models.User{FullName: "No Email", PasswordHash: "hash"}), repository.ErrInvalidData)
}

func TestWalletRepository(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := newDB(t)
	repo := postgres.NewWalletRepository(db)
	user := createUser(t, db, "a@example.com")
	usd := createWallet(t, db, user.ID, "USD")
	inr := createWallet(t, db, user.ID, "INR")

	got, err := repo.GetByID(ctx, inr.ID)
	if err != nil || *got != *inr {
		t.Errorf("GetByID() = %+v, %v; want %+v", got, err, inr)
	}
	list, err := repo.ListByUserID(ctx, user.ID)
	if err != nil || len(list) != 2 || list[0] != *inr || list[1] != *usd {
		t.Errorf("ListByUserID() = %+v, %v; want INR then USD", list, err)
	}

	_, err = repo.GetByID(ctx, missingID)
	wantErr(t, "missing ID", err, repository.ErrNotFound)
	wantErr(t, "duplicate currency", repo.Create(ctx, &models.Wallet{UserID: user.ID, Currency: "INR"}), repository.ErrAlreadyExists)
	wantErr(t, "missing user", repo.Create(ctx, &models.Wallet{UserID: missingID, Currency: "INR"}), repository.ErrInvalidReference)
	wantErr(t, "negative balance", repo.Create(ctx, &models.Wallet{UserID: user.ID, Currency: "EUR", Balance: -1}), repository.ErrInvalidData)
	wantErr(t, "bad currency", repo.Create(ctx, &models.Wallet{UserID: user.ID, Currency: "rupee"}), repository.ErrInvalidData)

	_, err = db.Exec(ctx, "DELETE FROM users WHERE id = $1", user.ID)
	if err == nil {
		t.Error("deleted a user who still has wallets")
	}
}

func TestTransactionRepository(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := newDB(t)
	repo := postgres.NewTransactionRepository(db)
	a := createWallet(t, db, createUser(t, db, "a@example.com").ID, "INR").ID
	b := createWallet(t, db, createUser(t, db, "b@example.com").ID, "INR").ID

	deposit := &models.Transaction{Type: models.TransactionDeposit, ToWalletID: &a, Amount: 5000, Currency: "INR"}
	transfer := &models.Transaction{Type: models.TransactionTransfer, FromWalletID: &a, ToWalletID: &b, Amount: 1000, Currency: "INR"}
	for _, tx := range []*models.Transaction{deposit, transfer} {
		if err := repo.Create(ctx, tx); err != nil {
			t.Fatalf("create %s: %v", tx.Type, err)
		}
		if tx.Status != models.StatusPending {
			t.Errorf("new %s status = %s, want pending", tx.Type, tx.Status)
		}
	}

	if err := repo.UpdateStatus(ctx, transfer.ID, models.StatusCompleted); err != nil {
		t.Fatalf("UpdateStatus() error = %v", err)
	}
	got, err := repo.GetByID(ctx, transfer.ID)
	if err != nil {
		t.Fatalf("GetByID() error = %v", err)
	}
	if got.Status != models.StatusCompleted || got.Amount != 1000 || *got.FromWalletID != a || *got.ToWalletID != b || !got.UpdatedAt.After(got.CreatedAt) {
		t.Errorf("GetByID() = %+v", got)
	}

	list := func(wallet string, limit, offset int) (ids []string) {
		txs, err := repo.ListByWalletID(ctx, wallet, limit, offset)
		if err != nil {
			t.Fatalf("ListByWalletID() error = %v", err)
		}
		for _, tx := range txs {
			ids = append(ids, tx.ID)
		}
		return ids
	}
	if ids := list(a, 10, 0); len(ids) != 2 || ids[0] != transfer.ID || ids[1] != deposit.ID {
		t.Errorf("history of a = %v, want transfer then deposit", ids)
	}
	if ids := list(a, 1, 1); len(ids) != 1 || ids[0] != deposit.ID {
		t.Errorf("second page of a = %v, want deposit", ids)
	}
	if ids := list(b, 10, 0); len(ids) != 1 || ids[0] != transfer.ID {
		t.Errorf("history of b = %v, want transfer", ids)
	}

	missing := missingID
	invalid := []struct {
		name string
		tx   models.Transaction
		want error
	}{
		{"zero amount", models.Transaction{Type: models.TransactionDeposit, ToWalletID: &a, Currency: "INR"}, repository.ErrInvalidData},
		{"transfer to itself", models.Transaction{Type: models.TransactionTransfer, FromWalletID: &a, ToWalletID: &a, Amount: 1, Currency: "INR"}, repository.ErrInvalidData},
		{"transfer without source", models.Transaction{Type: models.TransactionTransfer, ToWalletID: &a, Amount: 1, Currency: "INR"}, repository.ErrInvalidData},
		{"deposit with source", models.Transaction{Type: models.TransactionDeposit, FromWalletID: &b, ToWalletID: &a, Amount: 1, Currency: "INR"}, repository.ErrInvalidData},
		{"missing wallet", models.Transaction{Type: models.TransactionDeposit, ToWalletID: &missing, Amount: 1, Currency: "INR"}, repository.ErrInvalidReference},
	}
	for _, tt := range invalid {
		wantErr(t, tt.name, repo.Create(ctx, &tt.tx), tt.want)
	}
	wantErr(t, "update missing", repo.UpdateStatus(ctx, missingID, models.StatusFailed), repository.ErrNotFound)
	wantErr(t, "unknown status", repo.UpdateStatus(ctx, deposit.ID, "lost"), repository.ErrInvalidData)
}

func TestIdempotencyRepository(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := newDB(t)
	repo := postgres.NewIdempotencyRepository(db)
	user := createUser(t, db, "a@example.com")
	other := createUser(t, db, "b@example.com")

	newKey := func(userID, key string, ttl time.Duration) *models.IdempotencyKey {
		return &models.IdempotencyKey{UserID: userID, Key: key, RequestHash: "hash", ExpiresAt: time.Now().Add(ttl)}
	}
	if err := repo.Create(ctx, newKey(user.ID, "k1", time.Hour)); err != nil {
		t.Fatalf("Create() error = %v", err)
	}
	wantErr(t, "same key", repo.Create(ctx, newKey(user.ID, "k1", time.Hour)), repository.ErrAlreadyExists)
	if err := repo.Create(ctx, newKey(other.ID, "k1", -time.Hour)); err != nil {
		t.Errorf("another user could not use the same key: %v", err)
	}

	got, err := repo.Get(ctx, user.ID, "k1")
	if err != nil || got.ResponseStatus != nil || got.ResponseBody != nil {
		t.Fatalf("Get() = %+v, %v; want no response yet", got, err)
	}
	if err := repo.SaveResponse(ctx, user.ID, "k1", 201, json.RawMessage(`{"id": 1}`)); err != nil {
		t.Fatalf("SaveResponse() error = %v", err)
	}
	got, err = repo.Get(ctx, user.ID, "k1")
	if err != nil || got.ResponseStatus == nil || *got.ResponseStatus != 201 || string(got.ResponseBody) != `{"id": 1}` {
		t.Errorf("Get() after save = %+v, %v", got, err)
	}
	wantErr(t, "save missing", repo.SaveResponse(ctx, user.ID, "nope", 200, json.RawMessage(`{}`)), repository.ErrNotFound)

	if n, err := repo.DeleteExpired(ctx); err != nil || n != 1 {
		t.Errorf("DeleteExpired() = %d, %v; want 1", n, err)
	}
	_, err = repo.Get(ctx, other.ID, "k1")
	wantErr(t, "expired key", err, repository.ErrNotFound)
	if _, err := repo.Get(ctx, user.ID, "k1"); err != nil {
		t.Errorf("live key was deleted: %v", err)
	}
}

// Repositories built on a transaction succeed or fail together.
func TestRepositoriesShareTransaction(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := newDB(t)

	tx, err := db.Begin(ctx)
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	user := createUser(t, tx, "a@example.com")
	createWallet(t, tx, user.ID, "INR")
	if err := tx.Rollback(ctx); err != nil {
		t.Fatalf("rollback: %v", err)
	}

	_, err = postgres.NewUserRepository(db).GetByID(ctx, user.ID)
	wantErr(t, "user after rollback", err, repository.ErrNotFound)
}

func TestCancelledContextStopsQuery(t *testing.T) {
	t.Parallel()
	db := newDB(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := postgres.NewUserRepository(db).GetByID(ctx, missingID)
	wantErr(t, "cancelled", err, context.Canceled)
}
