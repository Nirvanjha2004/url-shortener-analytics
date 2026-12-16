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

	"github.com/Nirvanjha2004/url-shortener-analytics/internal/config"
	"github.com/Nirvanjha2004/url-shortener-analytics/internal/handler"
	"github.com/Nirvanjha2004/url-shortener-analytics/internal/idgen"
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

	snowflake, err := idgen.NewSnowflake(cfg.NodeID)
	if err != nil {
		logger.Error("failed to initialize Snowflake ID generator", "error", err)
		os.Exit(1)
	}

	linkSvc := service.NewLinkService(repo, snowflake, cfg.BaseURL)
	linkHandler := handler.NewLinkHandler(linkSvc, logger)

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
		logger.Info("redirect-api listening", "addr", srv.Addr, "base_url", cfg.BaseURL, "node_id", cfg.NodeID)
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
			logger.Error("graceful shutdown failed", "error", err)
			os.Exit(1)
		}
		logger.Info("redirect-api stopped cleanly")
	case err := <-errCh:
		if err != nil {
			logger.Error("server exited with error", "error", err)
			os.Exit(1)
		}
	}
}
