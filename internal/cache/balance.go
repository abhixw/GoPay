// Package cache stores wallet balances in Redis so that reading them is fast.
// PostgreSQL stays the source of truth: losing everything in Redis is harmless.
package cache

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/redis/go-redis/v9"
)

const (
	// opTimeout keeps a slow Redis from slowing requests down much.
	opTimeout = 250 * time.Millisecond

	// versionTTL must be far longer than any request, so that a reader can
	// never outlive the version it saw.
	versionTTL = time.Hour
)

// Connect returns a client for a redis:// or rediss:// (TLS) URL. It does not
// contact Redis, so the application can start while Redis is down.
func Connect(url string) (*redis.Client, error) {
	opts, err := redis.ParseURL(url)
	if err != nil {
		// The original error can contain the URL, and so the password.
		return nil, errors.New("REDIS_URL is not a valid redis:// or rediss:// URL")
	}
	opts.DialTimeout = opTimeout
	opts.ReadTimeout = opTimeout
	opts.WriteTimeout = opTimeout
	opts.PoolTimeout = opTimeout
	opts.ContextTimeoutEnabled = true
	opts.DialerRetries = 1
	opts.MaxRetries = 1 // Covers a connection that Redis has closed.
	return redis.NewClient(opts), nil
}

// BalanceCache caches balances by user ID. Each user has two keys:
//
//	gopay:{<user id>}:balance  the balance in minor units
//	gopay:{<user id>}:version  a counter that every invalidation increases
//
// Without the version, a slow reader could load the old balance, lose the race
// with a transfer's invalidation, and then put the old balance back.
type BalanceCache struct {
	client *redis.Client
	ttl    time.Duration
}

// NewBalanceCache returns a BalanceCache whose entries expire after ttl.
func NewBalanceCache(client *redis.Client, ttl time.Duration) *BalanceCache {
	return &BalanceCache{client: client, ttl: ttl}
}

// The braces make Redis Cluster keep a user's keys on the same node.
func balanceKey(userID string) string { return "gopay:{" + userID + "}:balance" }
func versionKey(userID string) string { return "gopay:{" + userID + "}:version" }

// Get looks up a balance. On a miss, read the balance from the database and
// pass the returned version to Set.
func (c *BalanceCache) Get(ctx context.Context, userID string) (balance int64, version string, found bool, err error) {
	ctx, cancel := context.WithTimeout(ctx, opTimeout)
	defer cancel()

	values, err := c.client.MGet(ctx, balanceKey(userID), versionKey(userID)).Result()
	if err != nil {
		return 0, "", false, fmt.Errorf("get cached balance: %w", err)
	}
	version, _ = values[1].(string) // Empty if there is no version yet.

	text, ok := values[0].(string)
	if !ok {
		return 0, version, false, nil
	}
	balance, err = strconv.ParseInt(text, 10, 64)
	if err != nil {
		return 0, version, false, nil // Unreadable: treat as a miss and replace it.
	}
	return balance, version, true, nil
}

// setScript stores a balance only if the version is unchanged. Redis runs a
// script as one step, so nothing can happen between the check and the write.
var setScript = redis.NewScript(`
	if (redis.call('GET', KEYS[2]) or '') == ARGV[1] then
		redis.call('SET', KEYS[1], ARGV[2], 'PX', ARGV[3])
		return 1
	end
	return 0`)

// Set stores a balance that was read after Get returned version. It does
// nothing if the balance has been invalidated since then.
func (c *BalanceCache) Set(ctx context.Context, userID string, balance int64, version string) error {
	ctx, cancel := context.WithTimeout(ctx, opTimeout)
	defer cancel()

	keys := []string{balanceKey(userID), versionKey(userID)}
	if err := setScript.Run(ctx, c.client, keys, version, balance, c.ttl.Milliseconds()).Err(); err != nil {
		return fmt.Errorf("cache balance: %w", err)
	}
	return nil
}

// Invalidate removes the users' balances and stops readers that are already
// running from caching what they read. Call it after the database commits.
func (c *BalanceCache) Invalidate(ctx context.Context, userIDs ...string) error {
	// The money has already moved, so finish even if the client has gone.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*opTimeout)
	defer cancel()

	_, err := c.client.TxPipelined(ctx, func(pipe redis.Pipeliner) error {
		for _, id := range userIDs {
			pipe.Incr(ctx, versionKey(id))
			pipe.Expire(ctx, versionKey(id), versionTTL)
			pipe.Del(ctx, balanceKey(id))
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("invalidate cached balances: %w", err)
	}
	return nil
}

// Disabled is used when Redis is not configured. Every lookup is a miss.
type Disabled struct{}

// Get always reports a miss.
func (Disabled) Get(context.Context, string) (int64, string, bool, error) { return 0, "", false, nil }

// Set does nothing.
func (Disabled) Set(context.Context, string, int64, string) error { return nil }

// Invalidate does nothing.
func (Disabled) Invalidate(context.Context, ...string) error { return nil }
