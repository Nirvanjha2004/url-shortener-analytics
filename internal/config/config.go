package config

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
)

// Config holds runtime configuration for the redirect-api service.
type Config struct {
	Port              string
	BaseURL           string
	NodeID            int64
	DatabaseURL       string
	RedisAddr         string
	RedisPassword     string
	CacheTTL          time.Duration
	NegativeCacheTTL  time.Duration
	RateLimitRequests int
	RateLimitWindow   time.Duration
}

// Load reads configuration from environment variables with sensible local defaults.
func Load() (Config, error) {
	nodeID, err := getEnvInt64("NODE_ID", 1)
	if err != nil {
		return Config{}, fmt.Errorf("invalid NODE_ID: %w", err)
	}
	cacheTTLSec, err := getEnvInt64("CACHE_TTL_SECONDS", 86400) // 24 hours
	if err != nil || cacheTTLSec <= 0 {
		return Config{}, fmt.Errorf("invalid CACHE_TTL_SECONDS")
	}
	negCacheTTLSec, err := getEnvInt64("NEGATIVE_CACHE_TTL_SECONDS", 300) // 5 minutes
	if err != nil || negCacheTTLSec <= 0 {
		return Config{}, fmt.Errorf("invalid NEGATIVE_CACHE_TTL_SECONDS")
	}
	rateLimitReqs, err := getEnvInt64("RATE_LIMIT_REQUESTS", 60)
	if err != nil || rateLimitReqs <= 0 {
		return Config{}, fmt.Errorf("invalid RATE_LIMIT_REQUESTS")
	}
	rateLimitWinSec, err := getEnvInt64("RATE_LIMIT_WINDOW_SECONDS", 60)
	if err != nil || rateLimitWinSec <= 0 {
		return Config{}, fmt.Errorf("invalid RATE_LIMIT_WINDOW_SECONDS")
	}

	cfg := Config{
		Port:              getEnv("PORT", "8080"),
		BaseURL:           strings.TrimRight(getEnv("BASE_URL", "http://localhost:8080"), "/"),
		NodeID:            nodeID,
		DatabaseURL:       getEnv("DATABASE_URL", "postgres://urlshortener:urlshortener_secret@localhost:5433/urlshortener?sslmode=disable"),
		RedisAddr:         getEnv("REDIS_ADDR", "localhost:6379"),
		RedisPassword:     os.Getenv("REDIS_PASSWORD"),
		CacheTTL:          time.Duration(cacheTTLSec) * time.Second,
		NegativeCacheTTL:  time.Duration(negCacheTTLSec) * time.Second,
		RateLimitRequests: int(rateLimitReqs),
		RateLimitWindow:   time.Duration(rateLimitWinSec) * time.Second,
	}
	return cfg, nil
}

func getEnv(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}

func getEnvInt64(key string, fallback int64) (int64, error) {
	v := strings.TrimSpace(os.Getenv(key))
	if v == "" {
		return fallback, nil
	}
	return strconv.ParseInt(v, 10, 64)
}
