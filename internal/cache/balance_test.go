package cache

import (
	"context"
	"crypto/rand"
	"math"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
)

const ttl = 30 * time.Second

func newCache(t *testing.T) (*BalanceCache, *miniredis.Miniredis) {
	t.Helper()
	server := miniredis.RunT(t) // An in-memory Redis for tests.
	client, err := Connect("redis://" + server.Addr())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = client.Close() })
	return NewBalanceCache(client, ttl), server
}

// expect checks what is cached and returns the version.
func expect(t *testing.T, c *BalanceCache, what string, want int64, wantFound bool) string {
	t.Helper()
	got, version, found, err := c.Get(context.Background(), "u1")
	if err != nil || found != wantFound || got != want {
		t.Errorf("%s: Get() = %d, found %v, error %v; want %d, found %v", what, got, found, err, want, wantFound)
	}
	return version
}

func set(t *testing.T, c *BalanceCache, balance int64, version string) {
	t.Helper()
	if err := c.Set(context.Background(), "u1", balance, version); err != nil {
		t.Fatalf("Set() error = %v", err)
	}
}

func invalidate(t *testing.T, c *BalanceCache, ids ...string) {
	t.Helper()
	if err := c.Invalidate(context.Background(), ids...); err != nil {
		t.Fatalf("Invalidate() error = %v", err)
	}
}

func TestMissHitAndExpiry(t *testing.T) {
	c, server := newCache(t)
	version := expect(t, c, "empty cache", 0, false)
	set(t, c, math.MaxInt64, version)
	expect(t, c, "after set", math.MaxInt64, true)
	server.FastForward(ttl - time.Second)
	expect(t, c, "before expiry", math.MaxInt64, true)
	server.FastForward(2 * time.Second)
	expect(t, c, "after expiry", 0, false)
}

func TestInvalidate(t *testing.T) {
	c, _ := newCache(t)
	set(t, c, 100, expect(t, c, "empty cache", 0, false))
	invalidate(t, c, "someone-else")
	expect(t, c, "another user's invalidation", 100, true)
	invalidate(t, c, "someone-else", "u1")
	version := expect(t, c, "after invalidation", 0, false)
	set(t, c, 60, version)
	expect(t, c, "refilled", 60, true)
}

// A reader that loaded the balance before a transfer must not cache it after.
func TestSlowReaderCannotRestoreOldBalance(t *testing.T) {
	c, _ := newCache(t)
	for _, round := range []string{"first ever invalidation", "later invalidation"} {
		version := expect(t, c, round, 0, false) // The reader misses and loads 100.
		invalidate(t, c, "u1")                   // A transfer commits.
		set(t, c, 100, version)                  // The reader finishes too late.
		expect(t, c, round, 0, false)
	}
}

func TestUnreadableValueIsAMiss(t *testing.T) {
	c, server := newCache(t)
	if err := server.Set(balanceKey("u1"), "12.5"); err != nil {
		t.Fatal(err)
	}
	set(t, c, 100, expect(t, c, "unreadable", 0, false))
	expect(t, c, "replaced", 100, true)
}

func TestUnavailableRedisFailsFast(t *testing.T) {
	c, server := newCache(t)
	server.Close()

	start := time.Now()
	ctx := context.Background()
	_, _, found, getErr := c.Get(ctx, "u1")
	if getErr == nil || found || c.Set(ctx, "u1", 1, "") == nil || c.Invalidate(ctx, "u1") == nil {
		t.Error("want an error from every operation")
	}
	if elapsed := time.Since(start); elapsed > 3*time.Second {
		t.Errorf("took %v, want a fast failure", elapsed)
	}
}

func TestConnectErrorHidesPassword(t *testing.T) {
	for _, url := range []string{"redis://:s3cret@host:bad", "http://:s3cret@host"} {
		if _, err := Connect(url); err == nil || strings.Contains(err.Error(), "s3cret") {
			t.Errorf("Connect() error = %v, want one without the password", err)
		}
	}
}

// The client may disconnect right after its transfer commits.
func TestInvalidateIgnoresCancelledRequest(t *testing.T) {
	c, _ := newCache(t)
	set(t, c, 100, expect(t, c, "empty cache", 0, false))
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := c.Invalidate(ctx, "u1"); err != nil {
		t.Fatalf("Invalidate() error = %v", err)
	}
	expect(t, c, "after invalidation", 0, false)
}

// The other tests use an in-memory imitation. This one checks the same rules,
// including the Lua script, against a real Redis server.
func TestRealRedis(t *testing.T) {
	url := os.Getenv("TEST_REDIS_URL")
	if url == "" {
		t.Skip("TEST_REDIS_URL is not set")
	}
	client, err := Connect(url)
	if err != nil {
		t.Fatal(err)
	}
	ctx, id := context.Background(), "test-"+rand.Text()
	t.Cleanup(func() {
		client.Del(ctx, balanceKey(id), versionKey(id))
		_ = client.Close()
	})
	c := NewBalanceCache(client, 300*time.Millisecond)

	get := func(what string, want int64, wantFound bool) string {
		t.Helper()
		got, version, found, err := c.Get(ctx, id)
		if err != nil || got != want || found != wantFound {
			t.Fatalf("%s: Get() = %d, %v, %v; want %d, %v", what, got, found, err, want, wantFound)
		}
		return version
	}
	put := func(balance int64, version string) {
		t.Helper()
		if err := c.Set(ctx, id, balance, version); err != nil {
			t.Fatal(err)
		}
	}

	old := get("empty", 0, false)
	if err := c.Invalidate(ctx, id); err != nil {
		t.Fatal(err)
	}
	put(100, old)
	current := get("late write is refused", 0, false)
	put(math.MaxInt64, current)
	get("hit", math.MaxInt64, true)
	time.Sleep(400 * time.Millisecond)
	put(60, get("expired", 0, false))
	if err := c.Invalidate(ctx, id); err != nil {
		t.Fatal(err)
	}
	get("invalidated", 0, false)
}
