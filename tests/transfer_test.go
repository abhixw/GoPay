package tests

import (
	"context"
	"crypto/rand"
	"fmt"
	"net/http"
	"testing"

	"github.com/gin-gonic/gin"

	"gopay/internal/models"
	"gopay/internal/repository"
	"gopay/internal/repository/postgres"
)

const transferPath = "/api/v1/transfers"

// deposit adds money the way a real deposit would, including its ledger entry.
func (a *api) deposit(userID string, amount int64) {
	a.t.Helper()
	ctx := context.Background()
	err := postgres.NewTransactor(a.db).WithinTx(ctx, func(r repository.Repositories) error {
		w, err := r.Wallets.GetByUserID(ctx, userID, "INR")
		if err != nil {
			return err
		}
		tx := &models.Transaction{Type: models.TransactionDeposit, Status: models.StatusCompleted, ToWalletID: &w.ID, Amount: amount, Currency: "INR"}
		if err := r.Transactions.Create(ctx, tx); err != nil {
			return err
		}
		balance, err := r.Wallets.AddBalance(ctx, w.ID, amount)
		if err != nil {
			return err
		}
		return r.Ledger.Create(ctx, &models.LedgerEntry{TransactionID: tx.ID, WalletID: w.ID, Amount: amount, BalanceAfter: balance})
	})
	if err != nil {
		a.t.Fatalf("deposit: %v", err)
	}
}

func (a *api) balance(userID string) (n int64) {
	a.t.Helper()
	if err := a.db.QueryRow(context.Background(), "SELECT balance FROM wallets WHERE user_id = $1", userID).Scan(&n); err != nil {
		a.t.Fatal(err)
	}
	return n
}

func (a *api) expectBalances(name string, want map[string]int64) {
	a.t.Helper()
	for userID, balance := range want {
		if got := a.balance(userID); got != balance {
			a.t.Errorf("%s: balance = %d, want %d", name, got, balance)
		}
	}
}

// transfer uses a new idempotency key each time.
func (a *api) transfer(authz, receiver string, amount int64) reply {
	a.t.Helper()
	return a.transferRaw(authz, rand.Text(), fmt.Sprintf(`{"receiver_email":%q,"amount":%d,"currency":"INR"}`, receiver, amount))
}

func (a *api) transferRaw(authz, key, body string) reply {
	a.t.Helper()
	return a.send("POST", transferPath, http.Header{"Authorization": {authz}, "Idempotency-Key": {key}}, body)
}

// checkLedger verifies the accounting rules that must always hold.
func (a *api) checkLedger() {
	a.t.Helper()
	for rule, query := range map[string]string{
		"balance equals the sum of its entries": `
			SELECT count(*) FROM wallets w
			WHERE balance <> (SELECT coalesce(sum(amount), 0) FROM ledger_entries WHERE wallet_id = w.id)`,
		"transfer has one debit and one credit of its amount": `
			SELECT count(*) FROM transactions t
			WHERE type = 'transfer' AND (
				SELECT count(*) FILTER (WHERE wallet_id = t.from_wallet_id AND amount = -t.amount) <> 1
				    OR count(*) FILTER (WHERE wallet_id = t.to_wallet_id AND amount = t.amount) <> 1
				    OR count(*) <> 2
				FROM ledger_entries WHERE transaction_id = t.id)`,
		"balance_after is a correct running total": `
			SELECT count(*) FROM (
				SELECT balance_after, sum(amount) OVER (PARTITION BY wallet_id ORDER BY id) AS total FROM ledger_entries
			) e WHERE balance_after <> total`,
	} {
		var broken int
		if err := a.db.QueryRow(context.Background(), query).Scan(&broken); err != nil {
			a.t.Fatal(err)
		}
		if broken != 0 {
			a.t.Errorf("ledger rule broken %d times: %s", broken, rule)
		}
	}
}

func TestTransfer(t *testing.T) {
	t.Parallel()
	gin.SetMode(gin.TestMode)
	a := newAPI(t)
	ashaID, asha := a.signUp("asha@example.com")
	bobID, _ := a.signUp("bob@example.com")
	a.deposit(ashaID, 10000)

	r := a.transfer(asha, " BOB@example.com ", 2550)
	a.expect("transfer", r, 201, "")
	if r.Data["status"] != "completed" || r.Data["id"] == "" {
		t.Errorf("unexpected response: %s", r.raw)
	}
	a.expectBalances("after transfer", map[string]int64{ashaID: 7450, bobID: 2550})

	a.expect("one paisa too much", a.transfer(asha, "bob@example.com", 7451), 422, "INSUFFICIENT_BALANCE")
	a.expectBalances("after refusal", map[string]int64{ashaID: 7450, bobID: 2550})

	a.expect("entire balance", a.transfer(asha, "bob@example.com", 7450), 201, "")
	a.expectBalances("after emptying", map[string]int64{ashaID: 0, bobID: 10000})
	a.expect("empty wallet", a.transfer(asha, "bob@example.com", 1), 422, "INSUFFICIENT_BALANCE")

	if n := a.count("transactions"); n != 3 { // One deposit and two transfers.
		t.Errorf("transactions = %d, want 3", n)
	}
	a.checkLedger()

	for _, sql := range []string{"UPDATE ledger_entries SET amount = 1", "DELETE FROM ledger_entries", "TRUNCATE ledger_entries"} {
		if a.exec(sql) == nil {
			t.Errorf("the ledger allowed: %s", sql)
		}
	}
}

func TestTransferRejections(t *testing.T) {
	t.Parallel()
	gin.SetMode(gin.TestMode)
	a := newAPI(t)
	ashaID, asha := a.signUp("asha@example.com")
	bobID, bob := a.signUp("bob@example.com")
	carolID, _ := a.signUp("carol@example.com")
	a.deposit(ashaID, 10000)
	if err := a.exec("DELETE FROM wallets WHERE user_id = $1", carolID); err != nil {
		t.Fatal(err)
	}

	a.expect("no token", a.transfer("", "bob@example.com", 1), 401, "UNAUTHORIZED")
	a.expect("unknown receiver", a.transfer(asha, "nobody@example.com", 1), 404, "RECEIVER_NOT_FOUND")
	a.expect("receiver without wallet", a.transfer(asha, "carol@example.com", 1), 404, "RECEIVER_NOT_FOUND")
	a.expect("missing receiver", a.transfer(asha, " ", 1), 400, "VALIDATION_ERROR")
	a.expect("to self", a.transfer(asha, "ASHA@example.com", 1), 400, "SAME_WALLET")
	a.expect("zero", a.transfer(asha, "bob@example.com", 0), 400, "VALIDATION_ERROR")
	a.expect("negative", a.transfer(asha, "bob@example.com", -100), 400, "VALIDATION_ERROR")

	for name, fields := range map[string]string{
		"fraction":         `"amount":1.5,"currency":"INR"`,
		"text amount":      `"amount":"100","currency":"INR"`,
		"beyond int64":     `"amount":9223372036854775808,"currency":"INR"`,
		"missing amount":   `"currency":"INR"`,
		"missing currency": `"amount":1`,
		"other currency":   `"amount":1,"currency":"USD"`,
	} {
		a.expect(name, a.transferRaw(asha, rand.Text(), `{"receiver_email":"bob@example.com",`+fields+`}`), 400, "VALIDATION_ERROR")
	}

	// A sender in the body is ignored: the token decides who pays.
	a.expect("spoofed sender", a.transferRaw(bob, rand.Text(),
		`{"sender_id":"`+ashaID+`","receiver_email":"asha@example.com","amount":1,"currency":"INR"}`), 422, "INSUFFICIENT_BALANCE")

	a.expectBalances("after rejections", map[string]int64{ashaID: 10000, bobID: 0})
	if n := a.count("transactions"); n != 1 {
		t.Errorf("transactions = %d, want only the deposit", n)
	}
}

// Break each step of a transfer in turn. Nothing may be left behind.
func TestTransferRollsBack(t *testing.T) {
	t.Parallel()
	gin.SetMode(gin.TestMode)
	for name, breakStep := range map[string]string{
		"recording the transaction": "ALTER TABLE transactions ADD CONSTRAINT broken CHECK (type <> 'transfer')",
		"debit ledger entry":        "ALTER TABLE ledger_entries ADD CONSTRAINT broken CHECK (amount > 0)",
		"crediting the receiver":    "ALTER TABLE wallets ADD CONSTRAINT broken CHECK (balance <> 500)",
		"credit ledger entry":       "ALTER TABLE ledger_entries ADD CONSTRAINT broken CHECK (balance_after <> 500)",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			a := newAPI(t)
			ashaID, asha := a.signUp("asha@example.com")
			bobID, _ := a.signUp("bob@example.com")
			a.deposit(ashaID, 10000)
			if err := a.exec(breakStep); err != nil {
				t.Fatal(err)
			}

			a.expect("transfer", a.transfer(asha, "bob@example.com", 500), 500, "INTERNAL_ERROR")

			a.expectBalances("after rollback", map[string]int64{ashaID: 10000, bobID: 0})
			if txs, entries := a.count("transactions"), a.count("ledger_entries"); txs != 1 || entries != 1 {
				t.Errorf("transactions = %d, entries = %d; want only the deposit", txs, entries)
			}
			a.checkLedger()
		})
	}
}

// 30 simultaneous transfers of 100 against a balance of 1000: exactly 10 fit.
func TestConcurrentTransfersCannotOverspend(t *testing.T) {
	t.Parallel()
	gin.SetMode(gin.TestMode)
	a := newAPI(t)
	ashaID, asha := a.signUp("asha@example.com")
	bobID, _ := a.signUp("bob@example.com")
	a.deposit(ashaID, 1000)

	const n = 30
	statuses := make(chan int, n)
	for range n {
		go func() { statuses <- a.transfer(asha, "bob@example.com", 100).status }()
	}
	counts := map[int]int{}
	for range n {
		counts[<-statuses]++
	}

	if counts[201] != 10 || counts[422] != 20 {
		t.Errorf("statuses = %v, want 10 successes and 20 refusals", counts)
	}
	a.expectBalances("after the rush", map[string]int64{ashaID: 0, bobID: 1000})
	a.checkLedger()
}

// Transfers in every direction between three users. Locking wallets in
// different orders would deadlock and return 500s.
func TestConcurrentTransfersDoNotDeadlock(t *testing.T) {
	t.Parallel()
	gin.SetMode(gin.TestMode)
	a := newAPI(t)

	const start, rounds = 100000, 25
	emails := []string{"a@example.com", "b@example.com", "c@example.com"}
	ids, authz := make([]string, 3), make([]string, 3)
	for i, email := range emails {
		ids[i], authz[i] = a.signUp(email)
		a.deposit(ids[i], start)
	}

	// Everyone sends to both others equally, so balances end where they began.
	results := make(chan reply)
	n := 0
	for range rounds {
		for from := range 3 {
			for to := range 3 {
				if from != to {
					n++
					go func() { results <- a.transfer(authz[from], emails[to], 7) }()
				}
			}
		}
	}
	for range n {
		a.expect("transfer", <-results, 201, "")
	}

	a.expectBalances("after equal exchange", map[string]int64{ids[0]: start, ids[1]: start, ids[2]: start})
	if got := a.count("transactions"); got != n+3 {
		t.Errorf("transactions = %d, want %d", got, n+3)
	}
	a.checkLedger()
}
