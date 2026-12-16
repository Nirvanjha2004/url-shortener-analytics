package main

import (
	"context"
	"fmt"
	"log"
	"slices"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"

	"github.com/Nirvanjha2004/url-shortener-analytics/internal/cache"
	"github.com/Nirvanjha2004/url-shortener-analytics/internal/config"
	"github.com/Nirvanjha2004/url-shortener-analytics/internal/idgen"
	"github.com/Nirvanjha2004/url-shortener-analytics/internal/model"
	"github.com/Nirvanjha2004/url-shortener-analytics/internal/repository"
	"github.com/Nirvanjha2004/url-shortener-analytics/internal/service"
)

func main() {
	cfg, err := config.Load()
	if err != nil {
		log.Fatalf("load config: %v", err)
	}

	ctx := context.Background()
	pool, err := pgxpool.New(ctx, cfg.DatabaseURL)
	if err != nil {
		log.Fatalf("pgxpool: %v", err)
	}
	defer pool.Close()

	rdb := redis.NewClient(&redis.Options{
		Addr:     cfg.RedisAddr,
		Password: cfg.RedisPassword,
		PoolSize: 32,
	})
	defer rdb.Close()

	if err := rdb.Ping(ctx).Err(); err != nil {
		log.Fatalf("redis ping: %v", err)
	}

	repo := repository.NewPostgresLinkRepository(pool)
	if err := repo.EnsureSchema(ctx); err != nil {
		log.Fatalf("ensure schema: %v", err)
	}
	gen, err := idgen.NewSnowflake(cfg.NodeID)
	if err != nil {
		log.Fatalf("snowflake: %v", err)
	}

	// Service WITHOUT Redis cache (baseline: direct Postgres on every redirect)
	dbOnlySvc := service.NewLinkService(repo, gen, cfg.BaseURL)
	created, err := dbOnlySvc.CreateLink(ctx, model.CreateLinkRequest{
		LongURL: "https://engineering.example.com/posts/redis-cache-aside",
	})
	if err != nil {
		log.Fatalf("create benchmark link: %v", err)
	}

	// Service WITH Redis Cache-Aside + Negative Caching
	linkCache := cache.NewRedisLinkCache(rdb)
	cachedSvc := service.NewLinkService(repo, gen, cfg.BaseURL, service.WithCache(linkCache, cfg.CacheTTL, cfg.NegativeCacheTTL))

	const iterations = 500

	fmt.Printf("Benchmarking %d repeat lookups for short_code=%s...\n\n", iterations, created.ShortCode)

	dbLatencies := measure(iterations, func() error {
		_, err := dbOnlySvc.ResolveLink(ctx, created.ShortCode)
		return err
	})
	printReport("BEFORE (PostgreSQL only)", dbLatencies)

	cachedLatencies := measure(iterations, func() error {
		_, err := cachedSvc.ResolveLink(ctx, created.ShortCode)
		return err
	})
	printReport("AFTER  (Redis Cache-Aside)", cachedLatencies)

	// Negative caching check (50 lookups for an unknown code)
	const negIterations = 50
	unknownCode := fmt.Sprintf("missing-%d", time.Now().UnixNano())
	negLatencies := measure(negIterations, func() error {
		_, err := cachedSvc.ResolveLink(ctx, unknownCode)
		if err == service.ErrLinkNotFound {
			return nil
		}
		return err
	})
	printReport("NEGATIVE CACHE (unknown code)", negLatencies)

	stats := cachedSvc.CacheStats()
	fmt.Printf("\nCache Stats -> hits=%d negative_hits=%d misses=%d hit_ratio=%.2f%%\n",
		stats.Hits, stats.NegativeHits, stats.Misses, stats.HitRatio*100)
}

func measure(n int, fn func() error) []time.Duration {
	durs := make([]time.Duration, 0, n)
	for i := 0; i < n; i++ {
		start := time.Now()
		if err := fn(); err != nil {
			log.Fatalf("iteration %d failed: %v", i, err)
		}
		durs = append(durs, time.Since(start))
	}
	return durs
}

func printReport(label string, durs []time.Duration) {
	sorted := slices.Clone(durs)
	slices.Sort(sorted)
	p50 := sorted[len(sorted)*50/100]
	p95 := sorted[len(sorted)*95/100]
	p99 := sorted[len(sorted)*99/100]
	fmt.Printf("%-30s p50=%-10s p95=%-10s p99=%-10s\n", label, p50.Round(time.Microsecond), p95.Round(time.Microsecond), p99.Round(time.Microsecond))
}
