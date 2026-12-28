package tests

import (
	"context"
	"errors"
	"slices"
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

	// Money in and out must interleave correctly at every page boundary.
	for i := range 6 {
		tx := &models.Transaction{Type: models.TransactionTransfer, FromWalletID: &a, ToWalletID: &b, Amount: 1, Currency: "INR"}
		if i%3 == 0 {
			tx.FromWalletID, tx.ToWalletID = &b, &a
		}
		if err := repo.Create(ctx, tx); err != nil {
			t.Fatal(err)
		}
	}
	all, paged := list(a, 100, 0), []string{}
	for offset := 0; offset < 10; offset += 3 {
		paged = append(paged, list(a, 3, offset)...)
	}
	if len(all) != 8 || !slices.Equal(all, paged) {
		t.Errorf("pages = %v\nwant    %v", paged, all)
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

func hoursFromNow(hours int) time.Time { return time.Now().Add(time.Duration(hours) * time.Hour) }

func TestIdempotencyRepository(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := newDB(t)
	repo := postgres.NewIdempotencyRepository(db)
	user := createUser(t, db, "a@example.com")
	other := createUser(t, db, "b@example.com")
	wallet := createWallet(t, db, user.ID, "INR").ID

	// claim stores a key together with the transaction it belongs to.
	claim := func(key *models.IdempotencyKey) error {
		return postgres.NewTransactor(db).WithinTx(ctx, func(r repository.Repositories) error {
			if err := r.Idempotency.Create(ctx, key); err != nil {
				return err
			}
			return r.Transactions.Create(ctx, &models.Transaction{ID: key.TransactionID, Type: models.TransactionDeposit, ToWalletID: &wallet, Amount: 1, Currency: "INR"})
		})
	}

	k1 := newKey(user.ID, "k1", 1)
	if err := claim(k1); err != nil {
		t.Fatalf("claim: %v", err)
	}
	wantErr(t, "same key", claim(newKey(user.ID, "k1", 1)), repository.ErrAlreadyExists)
	if err := claim(newKey(other.ID, "k1", -1)); err != nil {
		t.Errorf("another user could not use the same key: %v", err)
	}

	got, err := repo.Get(ctx, user.ID, "k1")
	if err != nil || got.TransactionID != k1.TransactionID || got.RequestHash != "hash" {
		t.Errorf("Get() = %+v, %v; want transaction %s", got, err, k1.TransactionID)
	}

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
