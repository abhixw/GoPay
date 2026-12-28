package service

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"

	"gopay/internal/models"
	"gopay/internal/repository"
)

// fakeUsers is an in-memory UserRepository. If err is set, every call fails.
type fakeUsers struct {
	byEmail map[string]*models.User
	err     error
}

func (f *fakeUsers) Create(_ context.Context, u *models.User) error {
	if f.err != nil {
		return f.err
	}
	if _, ok := f.byEmail[u.Email]; ok {
		return repository.ErrAlreadyExists
	}
	u.ID = "id-" + u.Email
	f.byEmail[u.Email] = u
	return nil
}

func (f *fakeUsers) GetByEmail(_ context.Context, email string) (*models.User, error) {
	if f.err != nil {
		return nil, f.err
	}
	if u, ok := f.byEmail[email]; ok {
		return u, nil
	}
	return nil, repository.ErrNotFound
}

func (f *fakeUsers) GetByID(_ context.Context, id string) (*models.User, error) {
	if f.err != nil {
		return nil, f.err
	}
	for _, u := range f.byEmail {
		if u.ID == id {
			return u, nil
		}
	}
	return nil, repository.ErrNotFound
}

// fakeWallets is an in-memory WalletRepository. Methods it does not define
// come from the embedded nil interface and would panic if called.
type fakeWallets struct {
	repository.WalletRepository
	byUser map[string]*models.Wallet
	err    error
}

func (f *fakeWallets) Create(_ context.Context, w *models.Wallet) error {
	if f.err != nil {
		return f.err
	}
	f.byUser[w.UserID] = w
	return nil
}

func (f *fakeWallets) GetByUserID(_ context.Context, userID, currency string) (*models.Wallet, error) {
	if f.err != nil {
		return nil, f.err
	}
	if w, ok := f.byUser[userID]; ok && w.Currency == currency {
		return w, nil
	}
	return nil, repository.ErrNotFound
}

func (f *fakeWallets) LockByIDs(_ context.Context, ids ...string) (map[string]models.Wallet, error) {
	locked := map[string]models.Wallet{}
	for _, w := range f.byUser {
		if slices.Contains(ids, w.ID) {
			locked[w.ID] = *w
		}
	}
	return locked, f.err
}

func (f *fakeWallets) AddBalance(_ context.Context, id string, delta int64) (int64, error) {
	for _, w := range f.byUser {
		if w.ID == id {
			w.Balance += delta
			return w.Balance, f.err
		}
	}
	return 0, repository.ErrNotFound
}

// fakeTx runs the function without a real transaction. Rollback is covered by
// the integration tests.
type fakeTx struct{ repos repository.Repositories }

func (f fakeTx) WithinTx(_ context.Context, fn func(repository.Repositories) error) error {
	return fn(f.repos)
}

type fakeTokens struct{}

func (fakeTokens) Generate(userID string) (string, time.Duration, error) {
	return "token-for-" + userID, time.Minute, nil
}

const goodPassword = "correct horse battery"

func newAuth(t *testing.T, users *fakeUsers, wallets *fakeWallets) *AuthService {
	t.Helper()
	tx := fakeTx{repository.Repositories{Users: users, Wallets: wallets}}
	s, err := NewAuthService(users, tx, fakeTokens{}, bcrypt.MinCost) // Fast hashes for tests.
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestRegisterAndLogin(t *testing.T) {
	ctx := context.Background()
	users := &fakeUsers{byEmail: map[string]*models.User{}}
	wallets := &fakeWallets{byUser: map[string]*models.Wallet{}}
	s := newAuth(t, users, wallets)

	user, err := s.Register(ctx, "  Asha@Example.com ", " Asha Rao ", goodPassword)
	if err != nil {
		t.Fatalf("Register() error = %v", err)
	}
	if user.Email != "asha@example.com" || user.FullName != "Asha Rao" {
		t.Errorf("input was not normalized: %q, %q", user.Email, user.FullName)
	}
	if strings.Contains(user.PasswordHash, goodPassword) || !strings.HasPrefix(user.PasswordHash, "$2") {
		t.Errorf("password was not stored as a bcrypt hash")
	}

	wallet, err := NewWalletService(wallets, nil, nil).GetForUser(ctx, user.ID)
	if err != nil || wallet.Balance != 0 || wallet.Currency != models.CurrencyINR {
		t.Errorf("new wallet = %+v, %v; want an empty INR wallet", wallet, err)
	}

	if _, err := s.Register(ctx, "ASHA@example.com", "Copy", goodPassword); !errors.Is(err, ErrEmailTaken) {
		t.Errorf("duplicate email: error = %v, want ErrEmailTaken", err)
	}

	token, ttl, err := s.Login(ctx, "ASHA@example.com", goodPassword)
	if err != nil || token != "token-for-"+user.ID || ttl != time.Minute {
		t.Errorf("Login() = %q, %v, %v", token, ttl, err)
	}
	for name, c := range map[string][2]string{
		"wrong password": {"asha@example.com", "wrong password!"},
		"empty password": {"asha@example.com", ""},
		"unknown email":  {"nobody@example.com", goodPassword},
	} {
		if token, _, err := s.Login(ctx, c[0], c[1]); !errors.Is(err, ErrInvalidCredentials) || token != "" {
			t.Errorf("%s: Login() = %q, %v; want ErrInvalidCredentials", name, token, err)
		}
	}
}

func TestRegisterValidation(t *testing.T) {
	tests := []struct {
		name, email, fullName, password string
		ok                              bool
	}{
		{"shortest password", "a@example.com", "A", strings.Repeat("p", 12), true},
		{"longest password", "b@example.com", "A", strings.Repeat("p", 72), true},
		{"password too short", "a@example.com", "A", strings.Repeat("p", 11), false},
		{"password too long", "a@example.com", "A", strings.Repeat("p", 73), false},
		{"password too many bytes", "a@example.com", "A", strings.Repeat("é", 40), false},
		{"empty email", "", "A", goodPassword, false},
		{"malformed email", "not-an-email", "A", goodPassword, false},
		{"email with display name", "Bob <bob@example.com>", "A", goodPassword, false},
		{"email too long", strings.Repeat("a", 250) + "@example.com", "A", goodPassword, false},
		{"blank name", "a@example.com", "   ", goodPassword, false},
		{"name too long", "a@example.com", strings.Repeat("n", 101), goodPassword, false},
		{"name with NUL", "a@example.com", "A\x00B", goodPassword, false},
	}
	s := newAuth(t, &fakeUsers{byEmail: map[string]*models.User{}}, &fakeWallets{byUser: map[string]*models.Wallet{}})
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := s.Register(context.Background(), tt.email, tt.fullName, tt.password)
			var invalid *ValidationError
			if tt.ok && err != nil || !tt.ok && !errors.As(err, &invalid) {
				t.Errorf("Register() error = %v, want ok = %v", err, tt.ok)
			}
		})
	}
}

// A database outage must not look like a wrong password or a missing user.
func TestStorageErrorsAreNotAuthErrors(t *testing.T) {
	ctx := context.Background()
	down := errors.New("database is down")
	users := &fakeUsers{err: down}
	s := newAuth(t, users, &fakeWallets{err: down})

	_, registerErr := s.Register(ctx, "a@example.com", "A", goodPassword)
	_, _, loginErr := s.Login(ctx, "a@example.com", goodPassword)
	_, getErr := NewUserService(users).Get(ctx, "1")
	_, walletErr := NewWalletService(&fakeWallets{err: down}, nil, nil).GetForUser(ctx, "1")
	for name, err := range map[string]error{"Register": registerErr, "Login": loginErr, "Get": getErr, "GetForUser": walletErr} {
		if !errors.Is(err, down) || errors.Is(err, ErrInvalidCredentials) || errors.Is(err, ErrUserNotFound) || errors.Is(err, ErrWalletNotFound) {
			t.Errorf("%s() error = %v, want the storage error", name, err)
		}
	}
}
