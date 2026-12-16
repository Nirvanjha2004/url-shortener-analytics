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
	"github.com/Nirvanjha2004/url-shortener-analytics/internal/cache"
	"github.com/Nirvanjha2004/url-shortener-analytics/internal/config"
	"github.com/Nirvanjha2004/url-shortener-analytics/internal/handler"
	"github.com/Nirvanjha2004/url-shortener-analytics/internal/idgen"
	"github.com/Nirvanjha2004/url-shortener-analytics/internal/metrics"
	"github.com/Nirvanjha2004/url-shortener-analytics/internal/ratelimit"
	"github.com/Nirvanjha2004/url-shortener-analytics/internal/repository"
	"github.com/Nirvanjha2004/url-shortener-analytics/internal/service"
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

	repo := repository.NewPostgresLinkRepository(pool)
	if err := repo.EnsureSchema(ctx); err != nil {
		logger.Error("failed to ensure database schema", "error", err)
		os.Exit(1)
	}

	rdb := redis.NewClient(&redis.Options{
		Addr:     cfg.RedisAddr,
		Password: cfg.RedisPassword,
		PoolSize: 64,
	})
	defer rdb.Close()

	if err := rdb.Ping(ctx).Err(); err != nil {
		logger.Error("Redis ping failed", "addr", cfg.RedisAddr, "error", err)
		os.Exit(1)
	}

	linkCache := cache.NewRedisLinkCache(rdb)
	limiter := ratelimit.NewRedisLimiter(rdb, "rl:create:", cfg.RateLimitRequests, cfg.RateLimitWindow)

	// Non-blocking async click stream emitter
	streamWriter := analytics.NewRedisStreamWriter(rdb, cfg.StreamKey, 100000)
	clickEmitter := analytics.NewBufferedEmitter(streamWriter, 8192, 100, 200*time.Millisecond, logger)
	statsRepo := analytics.NewPostgresStatsRepository(pool)

	snowflake, err := idgen.NewSnowflake(cfg.NodeID)
	if err != nil {
		logger.Error("failed to initialize Snowflake ID generator", "error", err)
		os.Exit(1)
	}

	metricsReg := metrics.NewRegistry()

	linkSvc := service.NewLinkService(
		repo,
		snowflake,
		cfg.BaseURL,
		service.WithCache(linkCache, cfg.CacheTTL, cfg.NegativeCacheTTL),
		service.WithLogger(logger),
		service.WithMetrics(metricsReg),
	)
	linkHandler := handler.NewLinkHandler(
		linkSvc,
		logger,
		handler.WithRateLimiter(limiter),
		handler.WithClickEmitter(clickEmitter, cfg.IPHashSalt),
		handler.WithAnalyticsQuerier(statsRepo),
		handler.WithMetrics(metricsReg),
	)

	srv := &http.Server{
		Addr:              ":" + cfg.Port,
		Handler:           linkHandler.Routes(),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      10 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	errCh := make(chan error, 1)
	go func() {
		logger.Info("redirect-api listening",
			"addr", srv.Addr,
			"base_url", cfg.BaseURL,
			"node_id", cfg.NodeID,
			"redis_addr", cfg.RedisAddr,
			"stream_key", cfg.StreamKey,
		)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
		close(errCh)
	}()

	select {
	case <-ctx.Done():
		logger.Info("shutdown signal received")
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := srv.Shutdown(shutdownCtx); err != nil {
			logger.Error("HTTP server shutdown failed", "error", err)
		}
		if err := clickEmitter.Close(shutdownCtx); err != nil {
			logger.Error("click emitter drain failed", "error", err)
		}
		logger.Info("redirect-api stopped cleanly")
	case err := <-errCh:
		if err != nil {
			logger.Error("server exited with error", "error", err)
			os.Exit(1)
		}
	}
}
