package ratelimit

import (
	"context"
	"fmt"
	"time"

	"github.com/redis/go-redis/v9"
)

// Result holds the decision and metadata for a rate limit check.
type Result struct {
	Allowed    bool
	Limit      int
	Remaining  int
	RetryAfter time.Duration
}

// Limiter checks whether a request key (e.g., client IP) is within quota.
type Limiter interface {
	Allow(ctx context.Context, key string) (Result, error)
}

// atomicFixedWindowScript increments a key and sets its TTL atomically on first creation.
// Returns {current_count, pttl_ms}.
var atomicFixedWindowScript = redis.NewScript(`
local count = redis.call("INCR", KEYS[1])
if count == 1 then
    redis.call("PEXPIRE", KEYS[1], ARGV[1])
end
local pttl = redis.call("PTTL", KEYS[1])
return {count, pttl}
`)

// RedisLimiter implements a Redis-backed atomic fixed-window rate limiter.
type RedisLimiter struct {
	client *redis.Client
	prefix string
	limit  int
	window time.Duration
}

// NewRedisLimiter creates a RedisLimiter allowing `limit` requests per `window`.
func NewRedisLimiter(client *redis.Client, prefix string, limit int, window time.Duration) *RedisLimiter {
	if prefix == "" {
		prefix = "rl:create:"
	}
	return &RedisLimiter{
		client: client,
		prefix: prefix,
		limit:  limit,
		window: window,
	}
}

// Allow increments the counter for `key` and returns whether the request is allowed.
func (l *RedisLimiter) Allow(ctx context.Context, key string) (Result, error) {
	vals, err := atomicFixedWindowScript.Run(
		ctx,
		l.client,
		[]string{l.prefix + key},
		l.window.Milliseconds(),
	).Int64Slice()
	if err != nil {
		return Result{}, fmt.Errorf("redis rate limit script: %w", err)
	}
	if len(vals) != 2 {
		return Result{}, fmt.Errorf("unexpected rate limit script result length: %d", len(vals))
	}

	count := int(vals[0])
	pttlMs := vals[1]
	if pttlMs < 0 {
		pttlMs = l.window.Milliseconds()
	}

	remaining := l.limit - count
	if remaining < 0 {
		remaining = 0
	}

	return Result{
		Allowed:    count <= l.limit,
		Limit:      l.limit,
		Remaining:  remaining,
		RetryAfter: time.Duration(pttlMs) * time.Millisecond,
	}, nil
}
