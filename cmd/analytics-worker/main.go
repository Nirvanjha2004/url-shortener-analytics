package main

import (
	"context"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"

	"github.com/Nirvanjha2004/url-shortener-analytics/internal/analytics"
	"github.com/Nirvanjha2004/url-shortener-analytics/internal/config"
	"github.com/Nirvanjha2004/url-shortener-analytics/internal/repository"
)

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))

	cfg, err := config.Load()
	if err != nil {
		logger.Error("failed to load configuration", "error", err)
		os.Exit(1)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	pool, err := pgxpool.New(ctx, cfg.DatabaseURL)
	if err != nil {
		logger.Error("failed to connect to PostgreSQL", "error", err)
		os.Exit(1)
	}
	defer pool.Close()

	if err := pool.Ping(ctx); err != nil {
		logger.Error("PostgreSQL ping failed", "error", err)
		os.Exit(1)
	}

	// Ensure schema exists even if worker boots before redirect-api.
	linkRepo := repository.NewPostgresLinkRepository(pool)
	if err := linkRepo.EnsureSchema(ctx); err != nil {
		logger.Error("failed to ensure schema", "error", err)
		os.Exit(1)
	}

	rdb := redis.NewClient(&redis.Options{
		Addr:     cfg.RedisAddr,
		Password: cfg.RedisPassword,
		PoolSize: 16,
	})
	defer rdb.Close()

	if err := rdb.Ping(ctx).Err(); err != nil {
		logger.Error("Redis ping failed", "addr", cfg.RedisAddr, "error", err)
		os.Exit(1)
	}

	archiver, err := analytics.NewS3Archiver(ctx, analytics.S3Config{
		Endpoint:  cfg.S3Endpoint,
		Bucket:    cfg.S3Bucket,
		Region:    cfg.S3Region,
		AccessKey: cfg.S3AccessKey,
		SecretKey: cfg.S3SecretKey,
	})
	if err != nil {
		logger.Error("failed to initialize S3 archiver", "error", err)
		os.Exit(1)
	}
	if err := archiver.EnsureBucket(ctx); err != nil {
		logger.Error("failed to ensure S3 bucket", "bucket", cfg.S3Bucket, "error", err)
		os.Exit(1)
	}

	statsRepo := analytics.NewPostgresStatsRepository(pool)
	processor := analytics.NewBatchProcessor(statsRepo, archiver)
	consumer := analytics.NewRedisStreamConsumer(
		rdb,
		cfg.StreamKey,
		cfg.ConsumerGroup,
		cfg.ConsumerName,
		cfg.BatchSize,
		cfg.FlushInterval,
		processor,
		logger,
	)

	logger.Info("analytics-worker started",
		"stream", cfg.StreamKey,
		"group", cfg.ConsumerGroup,
		"consumer", cfg.ConsumerName,
		"batch_size", cfg.BatchSize,
		"flush_interval", cfg.FlushInterval.String(),
		"s3_bucket", cfg.S3Bucket,
		"s3_endpoint", cfg.S3Endpoint,
	)

	if err := consumer.Run(ctx); err != nil {
		logger.Error("analytics-worker exited with error", "error", err)
		os.Exit(1)
	}
	logger.Info("analytics-worker stopped cleanly")
}
