package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"

	"github.com/Nirvanjha2004/url-shortener-analytics/internal/analytics"
	"github.com/Nirvanjha2004/url-shortener-analytics/internal/config"
	"github.com/Nirvanjha2004/url-shortener-analytics/internal/metrics"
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

	metricsReg := metrics.NewRegistry()
	metricsMux := http.NewServeMux()
	metricsMux.Handle("GET /metrics", metricsReg.Handler())
	metricsMux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"status":"ok"}`))
	})
	metricsSrv := &http.Server{
		Addr:              ":" + cfg.WorkerMetricsPort,
		Handler:           metricsMux,
		ReadHeaderTimeout: 5 * time.Second,
	}
	go func() {
		if err := metricsSrv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			logger.Warn("worker metrics server error", "error", err)
		}
	}()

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
	consumer.SetOnBatchFlushed(func(eventCount int, dur time.Duration) {
		metricsReg.RecordETLBatch(eventCount, dur)
	})

	logger.Info("analytics-worker started",
		"stream", cfg.StreamKey,
		"group", cfg.ConsumerGroup,
		"consumer", cfg.ConsumerName,
		"batch_size", cfg.BatchSize,
		"flush_interval", cfg.FlushInterval.String(),
		"s3_bucket", cfg.S3Bucket,
		"metrics_port", cfg.WorkerMetricsPort,
	)

	if err := consumer.Run(ctx); err != nil {
		logger.Error("analytics-worker exited with error", "error", err)
		os.Exit(1)
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = metricsSrv.Shutdown(shutdownCtx)
	logger.Info("analytics-worker stopped cleanly")
}
