package tests

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5/pgxpool"

	"gopay/internal/models"
	"gopay/internal/repository"
	"gopay/internal/repository/postgres"
)

const payBob = `{"receiver_email":"bob@example.com","amount":100,"currency":"INR"}`

// newPayer returns an API where asha has 1000 paise and bob has none.
func newPayer(t *testing.T) (a *api, asha, ashaID, bobID string) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	a = newAPI(t)
	ashaID, asha = a.signUp("asha@example.com")
	bobID, _ = a.signUp("bob@example.com")
	a.deposit(ashaID, 1000)
	return a, asha, ashaID, bobID
}

func (r reply) replayed() bool { return r.header.Get("Idempotency-Replayed") == "true" }

func TestSameRequestTwice(t *testing.T) {
	t.Parallel()
	a, asha, ashaID, bobID := newPayer(t)

	first := a.transferRaw(asha, "key-1", payBob)
	a.expect("first", first, 201, "")
	if first.replayed() {
		t.Error("first request is marked as a replay")
	}
	// The same request, written differently.
	for _, body := range []string{payBob, `{ "currency":"INR", "amount":100, "receiver_email":" BOB@Example.com" }`} {
		again := a.transferRaw(asha, "key-1", body)
		a.expect("repeat", again, 201, "")
		if again.raw != first.raw || !again.replayed() {
			t.Errorf("repeat = %s (replayed %v), want the original %s", again.raw, again.replayed(), first.raw)
		}
	}
	a.expectBalances("after repeats", map[string]int64{ashaID: 900, bobID: 100})

	// Spend the rest: a replay must not depend on the current balance.
	a.expect("new key", a.transfer(asha, "bob@example.com", 900), 201, "")
	if r := a.transferRaw(asha, "key-1", payBob); r.raw != first.raw {
		t.Errorf("repeat with an empty wallet = %s, want the original", r.raw)
	}
	a.checkLedger()
}

func TestSameKeyDifferentPayload(t *testing.T) {
	t.Parallel()
	a, asha, ashaID, bobID := newPayer(t)
	a.signUp("carol@example.com")

	a.expect("first", a.transferRaw(asha, "key-1", payBob), 201, "")
	a.expect("other amount", a.transferRaw(asha, "key-1", strings.Replace(payBob, "100", "200", 1)), 422, "IDEMPOTENCY_KEY_REUSED")
	a.expect("other receiver", a.transferRaw(asha, "key-1", strings.Replace(payBob, "bob", "carol", 1)), 422, "IDEMPOTENCY_KEY_REUSED")
	a.expectBalances("after misuse", map[string]int64{ashaID: 900, bobID: 100})
}

func TestKeysBelongToOneUser(t *testing.T) {
	t.Parallel()
	a, asha, ashaID, _ := newPayer(t)
	carolID, carol := a.signUp("carol@example.com")
	a.deposit(carolID, 1000)

	mine, hers := a.transferRaw(asha, "key-1", payBob), a.transferRaw(carol, "key-1", payBob)
	a.expect("asha", mine, 201, "")
	a.expect("carol", hers, 201, "")
	if hers.replayed() || mine.Data["id"] == hers.Data["id"] {
		t.Error("carol received asha's transfer")
	}
	a.expectBalances("both paid", map[string]int64{ashaID: 900, carolID: 900})
}

func TestConcurrentDuplicates(t *testing.T) {
	t.Parallel()
	a, asha, ashaID, bobID := newPayer(t)

	const n = 30
	replies := make(chan reply, n)
	for range n {
		go func() { replies <- a.transferRaw(asha, "key-1", payBob) }()
	}
	ids, originals := map[any]bool{}, 0
	for range n {
		r := <-replies
		a.expect("duplicate", r, 201, "")
		ids[r.Data["id"]] = true
		if !r.replayed() {
			originals++
		}
	}
	if len(ids) != 1 || originals != 1 {
		t.Errorf("got %d transfer IDs and %d originals, want 1 of each", len(ids), originals)
	}
	a.expectBalances("after duplicates", map[string]int64{ashaID: 900, bobID: 100})
	a.checkLedger()
}

func TestConcurrentConflictingPayloads(t *testing.T) {
	t.Parallel()
	a, asha, ashaID, _ := newPayer(t)

	const n = 10 // Ten different amounts, one key.
	statuses := make(chan int, n)
	for i := range n {
		go func() {
			statuses <- a.transferRaw(asha, "key-1", strings.Replace(payBob, "100", "10"+string(rune('0'+i)), 1)).status
		}()
	}
	counts := map[int]int{}
	for range n {
		counts[<-statuses]++
	}
	if counts[201] != 1 || counts[422] != n-1 {
		t.Errorf("statuses = %v, want one 201 and %d 422s", counts, n-1)
	}
	if got := a.balance(ashaID); got > 900 || got < 891 {
		t.Errorf("balance = %d, want exactly one transfer deducted", got)
	}
}

// A failed transfer leaves no key behind, so the same key works on retry.
func TestRetryAfterFailure(t *testing.T) {
	t.Parallel()
	a, asha, ashaID, bobID := newPayer(t)

	big := strings.Replace(payBob, "100", "1500", 1)
	a.expect("too much", a.transferRaw(asha, "key-1", big), 422, "INSUFFICIENT_BALANCE")
	a.deposit(ashaID, 1000)
	a.expect("retry after deposit", a.transferRaw(asha, "key-1", big), 201, "")
	a.expectBalances("after retry", map[string]int64{ashaID: 500, bobID: 1500})

	// The credit entry is the last write, so everything before it must undo.
	if err := a.exec("ALTER TABLE ledger_entries ADD CONSTRAINT broken CHECK (balance_after <> 1600)"); err != nil {
		t.Fatal(err)
	}
	a.expect("database failure", a.transferRaw(asha, "key-2", payBob), 500, "INTERNAL_ERROR")
	if n := a.count("idempotency_keys"); n != 1 {
		t.Errorf("keys = %d, want 1: the failed request kept its key", n)
	}
	a.expectBalances("after failure", map[string]int64{ashaID: 500, bobID: 1500})

	if err := a.exec("ALTER TABLE ledger_entries DROP CONSTRAINT broken"); err != nil {
		t.Fatal(err)
	}
	retry := a.transferRaw(asha, "key-2", payBob)
	a.expect("retry after recovery", retry, 201, "")
	if retry.replayed() {
		t.Error("retry was treated as a replay of a failed request")
	}
	a.expectBalances("after recovery", map[string]int64{ashaID: 400, bobID: 1600})
	a.checkLedger()
}

func TestRetryAfterRestart(t *testing.T) {
	t.Parallel()
	a, asha, ashaID, bobID := newPayer(t)
	first := a.transferRaw(asha, "key-1", payBob)
	a.expect("before restart", first, 201, "")

	// New pool, services and router: only the database survives.
	poolConfig := a.db.Config()
	a.db.Close()
	pool, err := pgxpool.NewWithConfig(context.Background(), poolConfig)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	restarted := newAPIOn(t, pool)

	again := restarted.transferRaw(asha, "key-1", payBob)
	restarted.expect("after restart", again, 201, "")
	if again.raw != first.raw || !again.replayed() {
		t.Errorf("after restart = %s, want the original %s", again.raw, first.raw)
	}
	restarted.expectBalances("after restart", map[string]int64{ashaID: 900, bobID: 100})
}

func TestIdempotencyKeyIsValidated(t *testing.T) {
	t.Parallel()
	a, asha, ashaID, _ := newPayer(t)
	for name, keys := range map[string][]string{
		"missing":  nil,
		"empty":    {""},
		"space":    {"a b"},
		"too long": {strings.Repeat("k", 256)},
		"two keys": {"key-1", "key-2"},
	} {
		a.expect(name, a.send("POST", transferPath, http.Header{"Authorization": {asha}, "Idempotency-Key": keys}, payBob), 400, "VALIDATION_ERROR")
	}
	a.expectBalances("nothing sent", map[string]int64{ashaID: 1000})
}

// PostgreSQL itself refuses to commit a key without its transaction.
func TestKeyCannotOutliveItsTransaction(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := newDB(t)
	user := createUser(t, db, "a@example.com")

	err := postgres.NewTransactor(db).WithinTx(ctx, func(r repository.Repositories) error {
		return r.Idempotency.Create(ctx, newKey(user.ID, "key-1", 1))
	})
	wantErr(t, "commit", err, repository.ErrInvalidReference)

	_, err = postgres.NewIdempotencyRepository(db).Get(ctx, user.ID, "key-1")
	wantErr(t, "get", err, repository.ErrNotFound)
}

func newKey(userID, key string, hours int) *models.IdempotencyKey {
	return &models.IdempotencyKey{UserID: userID, Key: key, RequestHash: "hash", ExpiresAt: hoursFromNow(hours)}
}
