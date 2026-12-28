package tests

import (
	"context"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"gopay/internal/repository/postgres"
)

// PostgreSQL cannot store a NUL byte, so one in an email must be rejected
// before it reaches a query and causes a 500.
func TestNULByteInEmail(t *testing.T) {
	t.Parallel()
	a, asha, _, _ := newPayer(t)
	const email = `a\u0000@example.com`
	a.expect("login", a.do("POST", loginPath, "", `{"email":"`+email+`","password":"x"}`), 401, "INVALID_CREDENTIALS")
	a.expect("transfer", a.transferRaw(asha, "key-1", strings.Replace(payBob, "bob@example.com", email, 1)), 400, "VALIDATION_ERROR")
}

// bcrypt ignores everything after 72 bytes, so without a length check a
// 72-byte password would also accept itself followed by anything.
func TestLongPasswordIsNotTruncated(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	long := strings.Repeat("p", 72)
	a.expect("register", a.do("POST", registerPath, "", `{"email":"a@example.com","full_name":"A","password":"`+long+`"}`), 201, "")
	a.expect("exact password", a.do("POST", loginPath, "", `{"email":"a@example.com","password":"`+long+`"}`), 200, "")
	a.expect("password with a suffix", a.do("POST", loginPath, "", `{"email":"a@example.com","password":"`+long+`x"}`), 401, "INVALID_CREDENTIALS")
}

// A transfer stuck behind a lock must give up, change nothing, and say that
// retrying is worthwhile.
func TestTransferTimesOutWaitingForLock(t *testing.T) {
	t.Parallel()
	a, asha, ashaID, bobID := newPayer(t)
	ctx := context.Background()
	blocker, err := a.db.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = blocker.Rollback(ctx) }()
	if _, err := blocker.Exec(ctx, "SELECT 1 FROM wallets WHERE user_id = $1 FOR UPDATE", bobID); err != nil {
		t.Fatal(err)
	}

	request := func(timeout time.Duration, cancelled bool) int {
		reqCtx, cancel := context.WithTimeout(ctx, timeout)
		defer cancel()
		if cancelled {
			time.AfterFunc(50*time.Millisecond, cancel)
		}
		req := httptest.NewRequestWithContext(reqCtx, "POST", transferPath, strings.NewReader(payBob))
		req.Header = http.Header{"Authorization": {asha}, "Idempotency-Key": {"key-1"}}
		rec := httptest.NewRecorder()
		a.router.ServeHTTP(rec, req)
		return rec.Code
	}
	if got := request(200*time.Millisecond, false); got != http.StatusServiceUnavailable {
		t.Errorf("timed out: status = %d, want 503", got)
	}
	if got := request(5*time.Second, true); got != 499 {
		t.Errorf("client gone: status = %d, want 499", got)
	}

	if err := blocker.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	a.expectBalances("while blocked", map[string]int64{ashaID: 1000, bobID: 0})
	a.expect("retry", a.transferRaw(asha, "key-1", payBob), 201, "")
	a.expectBalances("after retry", map[string]int64{ashaID: 900, bobID: 100})
}

func TestTransferEdgeCases(t *testing.T) {
	t.Parallel()
	a, asha, ashaID, bobID := newPayer(t)

	// The receiver's balance would no longer fit in an int64.
	if err := a.exec("UPDATE wallets SET balance = $2 WHERE user_id = $1", bobID, int64(math.MaxInt64-99)); err != nil {
		t.Fatal(err)
	}
	a.expect("overflow", a.transferRaw(asha, "key-1", payBob), 400, "VALIDATION_ERROR")
	a.expect("largest that fits", a.transfer(asha, "bob@example.com", 99), 201, "")
	a.expectBalances("after overflow", map[string]int64{ashaID: 901, bobID: math.MaxInt64})

	carolID, carol := a.signUp("carol@example.com")
	if err := a.exec("DELETE FROM wallets WHERE user_id = $1", carolID); err != nil {
		t.Fatal(err)
	}
	a.expect("sender without wallet", a.transferRaw(carol, "key-1", payBob), 404, "WALLET_NOT_FOUND")
}

// now() is when a database transaction began. One that began early but waited
// for a lock would move updated_at backwards.
func TestUpdatedAtNeverGoesBack(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := newDB(t)
	wallet := createWallet(t, db, createUser(t, db, "a@example.com").ID, "INR")

	err := pgx.BeginFunc(ctx, db, func(early pgx.Tx) error {
		if _, err := early.Exec(ctx, "SELECT now()"); err != nil {
			return err
		}
		time.Sleep(5 * time.Millisecond)
		if _, err := postgres.NewWalletRepository(db).AddBalance(ctx, wallet.ID, 1); err != nil {
			return err
		}
		before, err := postgres.NewWalletRepository(db).GetByID(ctx, wallet.ID)
		if err != nil {
			return err
		}
		if _, err := postgres.NewWalletRepository(early).AddBalance(ctx, wallet.ID, 1); err != nil {
			return err
		}
		after, err := postgres.NewWalletRepository(early).GetByID(ctx, wallet.ID)
		if err != nil {
			return err
		}
		if after.UpdatedAt.Before(before.UpdatedAt) {
			t.Errorf("updated_at went back from %v to %v", before.UpdatedAt, after.UpdatedAt)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
