package tests

import (
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"

	"gopay/internal/cache"
)

// newCachedPayer is newPayer with a balance cache in front of the database.
func newCachedPayer(t *testing.T) (a *api, server *miniredis.Miniredis, asha, ashaID, bobID string) {
	t.Helper()
	plain, asha, ashaID, bobID := newPayer(t)
	server = miniredis.RunT(t)
	client, err := cache.Connect("redis://" + server.Addr())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = client.Close() })
	return newAPIWith(t, plain.db, cache.NewBalanceCache(client, 30*time.Second)), server, asha, ashaID, bobID
}

func (a *api) expectShown(name, authz string, want int64) {
	a.t.Helper()
	r := a.do("GET", balancePath, authz, "")
	a.expect(name, r, 200, "")
	if got, _ := r.Data["amount"].(float64); int64(got) != want { // Small enough to be exact.
		a.t.Errorf("%s: shown balance = %s, want %d", name, r.raw, want)
	}
}

func (a *api) login(email string) string {
	a.t.Helper()
	r := a.do("POST", loginPath, "", `{"email":"`+email+`","password":"`+password+`"}`)
	token, _ := r.Data["access_token"].(string)
	return "Bearer " + token
}

func TestBalanceIsCachedUntilItExpires(t *testing.T) {
	t.Parallel()
	a, server, asha, ashaID, _ := newCachedPayer(t)

	a.expectShown("miss", asha, 1000)
	// Change the database behind the cache's back to see which one answers.
	if err := a.exec("UPDATE wallets SET balance = 5 WHERE user_id = $1", ashaID); err != nil {
		t.Fatal(err)
	}
	a.expectShown("hit", asha, 1000)
	server.FastForward(31 * time.Second)
	a.expectShown("expired", asha, 5)
}

func TestTransferInvalidatesBothBalances(t *testing.T) {
	t.Parallel()
	a, server, asha, _, _ := newCachedPayer(t)
	bob := a.login("bob@example.com")
	a.expectShown("asha before", asha, 1000)
	a.expectShown("bob before", bob, 0)

	a.expect("transfer", a.transferRaw(asha, "key-1", payBob), 201, "")
	a.expectShown("asha after", asha, 900)
	a.expectShown("bob after", bob, 100)

	// If the server had crashed before invalidating, the client's retry
	// must repair the cache.
	for _, key := range server.Keys() {
		if strings.HasSuffix(key, ":balance") {
			if err := server.Set(key, "777"); err != nil {
				t.Fatal(err)
			}
		}
	}
	a.expect("retry", a.transferRaw(asha, "key-1", payBob), 201, "")
	a.expectShown("asha after retry", asha, 900)
	a.expectShown("bob after retry", bob, 100)
}

// Once a transfer has returned, nobody may see the old balance, even while
// other requests keep filling the cache.
func TestNoStaleBalanceUnderLoad(t *testing.T) {
	t.Parallel()
	a, _, asha, _, _ := newCachedPayer(t)
	bob := a.login("bob@example.com")

	stop := make(chan struct{})
	var readers sync.WaitGroup
	for _, authz := range []string{asha, bob, asha, bob} {
		readers.Go(func() {
			for {
				select {
				case <-stop:
					return
				default:
					a.do("GET", balancePath, authz, "")
				}
			}
		})
	}
	for i := int64(1); i <= 100; i++ {
		a.expect("transfer", a.transfer(asha, "bob@example.com", 1), 201, "")
		a.expectShown("asha", asha, 1000-i)
		a.expectShown("bob", bob, i)
	}
	close(stop)
	readers.Wait()
}

// Transfers never trust the cache.
func TestWrongCacheCannotCauseOverspending(t *testing.T) {
	t.Parallel()
	a, server, asha, ashaID, bobID := newCachedPayer(t)
	if err := server.Set("gopay:{"+ashaID+"}:balance", "999999"); err != nil {
		t.Fatal(err)
	}
	a.expectShown("poisoned cache is in use", asha, 999999)
	a.expect("overspend", a.transfer(asha, "bob@example.com", 1001), 422, "INSUFFICIENT_BALANCE")
	a.expectBalances("unchanged", map[string]int64{ashaID: 1000, bobID: 0})
}

func TestRedisUnavailable(t *testing.T) {
	t.Parallel()
	a, server, asha, ashaID, bobID := newCachedPayer(t)
	a.expectShown("before outage", asha, 1000)

	server.Close()
	a.expectShown("balance during outage", asha, 1000)
	first := a.transferRaw(asha, "key-1", payBob)
	a.expect("transfer during outage", first, 201, "")
	a.expectShown("balance after transfer", asha, 900)
	a.expect("retry during outage", a.transferRaw(asha, "key-1", payBob), 201, "")
	a.expectBalances("one transfer", map[string]int64{ashaID: 900, bobID: 100})
	a.checkLedger()
	if !strings.Contains(a.logs.String(), "cached balances") {
		t.Error("the outage was not logged")
	}

	// The missed invalidation can show an old balance, but only until the TTL.
	if err := server.Restart(); err != nil {
		t.Fatal(err)
	}
	server.FastForward(31 * time.Second)
	a.expectShown("after recovery", asha, 900)
}

func TestCacheHoldsNothingPersonal(t *testing.T) {
	t.Parallel()
	a, server, asha, ashaID, bobID := newCachedPayer(t)
	a.expect("transfer", a.transferRaw(asha, "key-1", payBob), 201, "")
	a.expectShown("asha", asha, 900)

	allowed := map[string]bool{
		"gopay:{" + ashaID + "}:balance": true, "gopay:{" + ashaID + "}:version": true, "gopay:{" + bobID + "}:version": true,
	}
	for _, key := range server.Keys() {
		value, err := server.Get(key)
		if err != nil || !allowed[key] || strings.Trim(value, "0123456789") != "" {
			t.Errorf("unexpected cache entry %q = %q (%v)", key, value, err)
		}
		if server.TTL(key) <= 0 {
			t.Errorf("%s never expires", key)
		}
	}
}
