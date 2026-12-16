package cache

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/redis/go-redis/v9"
)

const (
	keyPrefix        = "link:"
	negativeSentinel = "__NOT_FOUND__"
)

// Status represents the outcome of a cache lookup.
type Status int

const (
	StatusMiss Status = iota
	StatusHit
	StatusNegativeHit
)

// LinkCache defines cache operations for short-code lookups.
type LinkCache interface {
	Get(ctx context.Context, shortCode string) (string, Status, error)
	Set(ctx context.Context, shortCode, longURL string, ttl time.Duration) error
	SetNegative(ctx context.Context, shortCode string, ttl time.Duration) error
	Ping(ctx context.Context) error
}

// RedisLinkCache implements LinkCache backed by Redis.
type RedisLinkCache struct {
	client *redis.Client
}

// NewRedisLinkCache creates a new RedisLinkCache wrapping a go-redis client.
func NewRedisLinkCache(client *redis.Client) *RedisLinkCache {
	return &RedisLinkCache{client: client}
}

// Get checks Redis for key `link:<short_code>`.
func (c *RedisLinkCache) Get(ctx context.Context, shortCode string) (string, Status, error) {
	val, err := c.client.Get(ctx, keyPrefix+shortCode).Result()
	if err != nil {
		if errors.Is(err, redis.Nil) {
			return "", StatusMiss, nil
		}
		return "", StatusMiss, fmt.Errorf("redis get %s: %w", shortCode, err)
	}
	if val == negativeSentinel {
		return "", StatusNegativeHit, nil
	}
	return val, StatusHit, nil
}

// Set caches a valid short_code -> long_url mapping with the given TTL.
func (c *RedisLinkCache) Set(ctx context.Context, shortCode, longURL string, ttl time.Duration) error {
	if ttl <= 0 {
		return nil
	}
	if err := c.client.Set(ctx, keyPrefix+shortCode, longURL, ttl).Err(); err != nil {
		return fmt.Errorf("redis set %s: %w", shortCode, err)
	}
	return nil
}

// SetNegative caches a negative lookup sentinel so repeated invalid codes do not hit PostgreSQL.
func (c *RedisLinkCache) SetNegative(ctx context.Context, shortCode string, ttl time.Duration) error {
	if ttl <= 0 {
		return nil
	}
	if err := c.client.Set(ctx, keyPrefix+shortCode, negativeSentinel, ttl).Err(); err != nil {
		return fmt.Errorf("redis set negative %s: %w", shortCode, err)
	}
	return nil
}

// Ping verifies Redis connectivity.
func (c *RedisLinkCache) Ping(ctx context.Context) error {
	return c.client.Ping(ctx).Err()
}
