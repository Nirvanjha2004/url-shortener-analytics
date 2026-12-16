package config

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
)

// Config holds runtime configuration for redirect-api and analytics-worker services.
type Config struct {
	Port              string
	WorkerMetricsPort string
	BaseURL           string
	NodeID            int64
	DatabaseURL       string
	RedisAddr         string
	RedisPassword     string
	CacheTTL          time.Duration
	NegativeCacheTTL  time.Duration
	RateLimitRequests int
	RateLimitWindow   time.Duration

	// Analytics & Data Pipeline
	StreamKey     string
	ConsumerGroup string
	ConsumerName  string
	BatchSize     int
	FlushInterval time.Duration
	IPHashSalt    string

	// S3 / MinIO Data Lake
	S3Endpoint  string
	S3Bucket    string
	S3Region    string
	S3AccessKey string
	S3SecretKey string
}

// Load reads configuration from environment variables with sensible local defaults.
func Load() (Config, error) {
	nodeID, err := getEnvInt64("NODE_ID", 1)
	if err != nil {
		return Config{}, fmt.Errorf("invalid NODE_ID: %w", err)
	}
	cacheTTLSec, err := getEnvInt64("CACHE_TTL_SECONDS", 86400)
	if err != nil || cacheTTLSec <= 0 {
		return Config{}, fmt.Errorf("invalid CACHE_TTL_SECONDS")
	}
	negCacheTTLSec, err := getEnvInt64("NEGATIVE_CACHE_TTL_SECONDS", 300)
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
	batchSize, err := getEnvInt64("ETL_BATCH_SIZE", 500)
	if err != nil || batchSize <= 0 {
		return Config{}, fmt.Errorf("invalid ETL_BATCH_SIZE")
	}
	flushSec, err := getEnvInt64("ETL_FLUSH_INTERVAL_SECONDS", 5)
	if err != nil || flushSec <= 0 {
		return Config{}, fmt.Errorf("invalid ETL_FLUSH_INTERVAL_SECONDS")
	}

	hostname, _ := os.Hostname()
	if hostname == "" {
		hostname = "worker-1"
	}

	cfg := Config{
		Port:              getEnv("PORT", "8080"),
		WorkerMetricsPort: getEnv("WORKER_METRICS_PORT", "9091"),
		BaseURL:           strings.TrimRight(getEnv("BASE_URL", "http://localhost:8080"), "/"),
		NodeID:            nodeID,
		DatabaseURL:       getEnv("DATABASE_URL", "postgres://urlshortener:urlshortener_secret@localhost:5433/urlshortener?sslmode=disable"),
		RedisAddr:         getEnv("REDIS_ADDR", "localhost:6379"),
		RedisPassword:     os.Getenv("REDIS_PASSWORD"),
		CacheTTL:          time.Duration(cacheTTLSec) * time.Second,
		NegativeCacheTTL:  time.Duration(negCacheTTLSec) * time.Second,
		RateLimitRequests: int(rateLimitReqs),
		RateLimitWindow:   time.Duration(rateLimitWinSec) * time.Second,

		StreamKey:     getEnv("REDIS_STREAM_KEY", "clicks_stream"),
		ConsumerGroup: getEnv("REDIS_CONSUMER_GROUP", "analytics_workers"),
		ConsumerName:  getEnv("REDIS_CONSUMER_NAME", hostname),
		BatchSize:     int(batchSize),
		FlushInterval: time.Duration(flushSec) * time.Second,
		IPHashSalt:    getEnv("IP_HASH_SALT", "urlshortener-local-salt"),

		S3Endpoint:  getEnv("S3_ENDPOINT", "http://localhost:9000"),
		S3Bucket:    getEnv("S3_BUCKET", "url-shortener-analytics-lake"),
		S3Region:    getEnv("S3_REGION", "us-east-1"),
		S3AccessKey: getEnv("S3_ACCESS_KEY", "minioadmin"),
		S3SecretKey: getEnv("S3_SECRET_KEY", "minioadmin123"),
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
