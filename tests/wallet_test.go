package tests

import (
	"context"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	"gopay/internal/database"
	"gopay/internal/models"
	"gopay/internal/repository"
	"gopay/internal/repository/postgres"
)

const (
	walletPath  = "/api/v1/wallet"
	balancePath = "/api/v1/wallet/balance"
)

// signUp registers a user and returns their ID and Authorization header.
func (a *api) signUp(email string) (userID, authorization string) {
	a.t.Helper()
	r := a.do("POST", registerPath, "", `{"email":"`+email+`","full_name":"Test User","password":"`+password+`"}`)
	a.expect("register "+email, r, 201, "")
	login := a.do("POST", loginPath, "", `{"email":"`+email+`","password":"`+password+`"}`)
	a.expect("login "+email, login, 200, "")
	userID, _ = r.Data["id"].(string)
	token, _ := login.Data["access_token"].(string)
	return userID, "Bearer " + token
}

func (a *api) exec(sql string, args ...any) error {
	_, err := a.db.Exec(context.Background(), sql, args...)
	return err
}

func (a *api) count(table string) (n int) {
	a.t.Helper()
	if err := a.db.QueryRow(context.Background(), "SELECT count(*) FROM "+table).Scan(&n); err != nil {
		a.t.Fatal(err)
	}
	return n
}

func TestRegistrationCreatesWallet(t *testing.T) {
	t.Parallel()
	gin.SetMode(gin.TestMode)
	a := newAPI(t)
	_, authz := a.signUp("asha@example.com")

	r := a.do("GET", walletPath, authz, "")
	a.expect("wallet", r, 200, "")
	if r.Data["id"] == "" || !strings.Contains(r.raw, `"balance":{"amount":0,"currency":"INR","formatted":"0.00"}`) {
		t.Errorf("unexpected new wallet: %s", r.raw)
	}

	// A failed second registration must not add a wallet.
	a.expect("duplicate", a.do("POST", registerPath, "", `{"email":"asha@example.com","full_name":"Copy","password":"`+password+`"}`), 409, "EMAIL_TAKEN")
	if n := a.count("wallets"); n != 1 {
		t.Errorf("wallets = %d, want 1", n)
	}
}

// If the wallet cannot be created, the user must not be created either.
func TestRegistrationIsAtomic(t *testing.T) {
	t.Parallel()
	gin.SetMode(gin.TestMode)
	a := newAPI(t)
	if err := a.exec("ALTER TABLE wallets ADD CONSTRAINT block_inserts CHECK (currency <> 'INR')"); err != nil {
		t.Fatal(err)
	}

	a.expect("register", a.do("POST", registerPath, "", ashaJSON), 500, "INTERNAL_ERROR")
	if n := a.count("users"); n != 0 {
		t.Errorf("users = %d, want 0: the user was kept without a wallet", n)
	}
}

func TestWalletBalanceAndIsolation(t *testing.T) {
	t.Parallel()
	gin.SetMode(gin.TestMode)
	a := newAPI(t)
	ashaID, asha := a.signUp("asha@example.com")
	bobID, bob := a.signUp("bob@example.com")

	// 9007199254740993 cannot be represented exactly by a float64.
	const ashaBalance = `{"amount":9007199254740993,"currency":"INR","formatted":"90071992547409.93"}`
	const bobBalance = `{"amount":125050,"currency":"INR","formatted":"1250.50"}`
	for id, balance := range map[string]int64{ashaID: 9007199254740993, bobID: 125050} {
		if err := a.exec("UPDATE wallets SET balance = $2 WHERE user_id = $1", id, balance); err != nil {
			t.Fatal(err)
		}
	}

	for _, tt := range []struct{ name, authz, want string }{{"asha", asha, ashaBalance}, {"bob", bob, bobBalance}} {
		r := a.do("GET", balancePath, tt.authz, "")
		a.expect(tt.name, r, 200, "")
		if !strings.Contains(r.raw, tt.want) {
			t.Errorf("%s balance = %s, want %s", tt.name, r.raw, tt.want)
		}
		if r.header.Get("Cache-Control") != "no-store" {
			t.Errorf("%s: balance may be cached", tt.name)
		}
	}

	// Bob cannot select Asha's wallet, whatever he sends.
	r := a.do("GET", balancePath+"?user_id="+ashaID, bob, `{"user_id":"`+ashaID+`"}`)
	a.expect("other user's ID", r, 200, "")
	if !strings.Contains(r.raw, bobBalance) {
		t.Errorf("bob received another balance: %s", r.raw)
	}
	a.expect("path with an ID", a.do("GET", walletPath+"/"+ashaID, bob, ""), 404, "NOT_FOUND")
}

func TestWalletRejections(t *testing.T) {
	t.Parallel()
	gin.SetMode(gin.TestMode)
	a := newAPI(t)
	userID, authz := a.signUp("asha@example.com")

	for _, path := range []string{walletPath, balancePath} {
		a.expect("no token "+path, a.do("GET", path, "", ""), 401, "UNAUTHORIZED")
		a.expect("bad token "+path, a.do("GET", path, "Bearer abc", ""), 401, "UNAUTHORIZED")
		a.expect("wrong method "+path, a.do("POST", path, authz, `{"balance":100}`), 405, "METHOD_NOT_ALLOWED")
	}

	if err := a.exec("UPDATE wallets SET balance = balance - 1 WHERE user_id = $1", userID); err == nil {
		t.Error("the database allowed a negative balance")
	}

	if err := a.exec("DELETE FROM wallets"); err != nil {
		t.Fatal(err)
	}
	a.expect("missing wallet", a.do("GET", walletPath, authz, ""), 404, "WALLET_NOT_FOUND")
	a.expect("missing wallet balance", a.do("GET", balancePath, authz, ""), 404, "WALLET_NOT_FOUND")
}

func TestTransactionCurrencyMustMatchWallet(t *testing.T) {
	t.Parallel()
	db := newDB(t)
	inr := createWallet(t, db, createUser(t, db, "a@example.com").ID, "INR").ID
	usd := createWallet(t, db, createUser(t, db, "b@example.com").ID, "USD").ID

	repo := postgres.NewTransactionRepository(db)
	for name, tx := range map[string]models.Transaction{
		"deposit":  {Type: models.TransactionDeposit, ToWalletID: &inr, Amount: 1, Currency: "USD"},
		"transfer": {Type: models.TransactionTransfer, FromWalletID: &inr, ToWalletID: &usd, Amount: 1, Currency: "INR"},
	} {
		wantErr(t, name, repo.Create(context.Background(), &tx), repository.ErrInvalidReference)
	}
}

// Users registered before wallets were automatic get one from the migration.
func TestMigrationBackfillsWallets(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	pool := newSchema(t)

	migrateMu.Lock()
	defer migrateMu.Unlock()
	migrator, err := database.NewMigrator(pool)
	if err != nil {
		t.Fatal(err)
	}
	defer migrator.Close()

	if _, err := migrator.UpTo(ctx, 5); err != nil {
		t.Fatalf("up to 5: %v", err)
	}
	without := createUser(t, pool, "without@example.com")
	with := createUser(t, pool, "with@example.com")
	existing := createWallet(t, pool, with.ID, "INR")
	if _, err := migrator.Up(ctx); err != nil {
		t.Fatalf("up: %v", err)
	}

	repo := postgres.NewWalletRepository(pool)
	if w, err := repo.GetByUserID(ctx, without.ID, "INR"); err != nil || w.Balance != 0 {
		t.Errorf("backfilled wallet = %+v, %v", w, err)
	}
	if w, err := repo.GetByUserID(ctx, with.ID, "INR"); err != nil || w.ID != existing.ID {
		t.Errorf("existing wallet = %+v, %v; want it unchanged", w, err)
	}
}
