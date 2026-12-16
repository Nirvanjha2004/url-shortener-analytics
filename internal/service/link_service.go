package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"regexp"
	"strings"
	"sync/atomic"
	"time"

	"github.com/Nirvanjha2004/url-shortener-analytics/internal/cache"
	"github.com/Nirvanjha2004/url-shortener-analytics/internal/idgen"
	"github.com/Nirvanjha2004/url-shortener-analytics/internal/metrics"
	"github.com/Nirvanjha2004/url-shortener-analytics/internal/model"
	"github.com/Nirvanjha2004/url-shortener-analytics/internal/repository"
)

var (
	ErrInvalidURL     = errors.New("long_url must be a valid http or https URL")
	ErrInvalidAlias   = errors.New("custom_alias must be 3-32 alphanumeric, hyphen, or underscore characters")
	ErrReservedAlias  = errors.New("custom_alias uses a reserved path")
	ErrInvalidExpiry  = errors.New("expires_in_hours must be between 1 and 87600")
	ErrLinkNotFound   = errors.New("short link not found")
	ErrLinkExpired    = errors.New("short link has expired")
	ErrAliasTaken     = errors.New("custom alias is already in use")
	validAliasPattern = regexp.MustCompile(`^[a-zA-Z0-9_-]{3,32}$`)
	reservedAliases   = map[string]struct{}{
		"api":     {},
		"healthz": {},
		"readyz":  {},
		"metrics": {},
	}
)

// CacheStats captures runtime cache-aside hit/miss counters.
type CacheStats struct {
	Hits         int64   `json:"hits"`
	NegativeHits int64   `json:"negative_hits"`
	Misses       int64   `json:"misses"`
	HitRatio     float64 `json:"hit_ratio"`
}

// Option configures optional dependencies on LinkService.
type Option func(*LinkService)

// WithCache enables Redis Cache-Aside and negative caching on LinkService.
func WithCache(c cache.LinkCache, positiveTTL, negativeTTL time.Duration) Option {
	return func(s *LinkService) {
		s.cache = c
		s.cacheTTL = positiveTTL
		s.negativeCacheTTL = negativeTTL
	}
}

// WithLogger sets a structured logger on LinkService.
func WithLogger(logger *slog.Logger) Option {
	return func(s *LinkService) {
		if logger != nil {
			s.logger = logger
		}
	}
}

// WithMetrics attaches a Prometheus metrics registry to LinkService.
func WithMetrics(reg *metrics.Registry) Option {
	return func(s *LinkService) {
		s.metrics = reg
	}
}

// LinkService coordinates link creation and resolution.
type LinkService struct {
	repo             repository.LinkRepository
	cache            cache.LinkCache
	cacheTTL         time.Duration
	negativeCacheTTL time.Duration
	idGen            *idgen.Snowflake
	baseURL          string
	logger           *slog.Logger
	metrics          *metrics.Registry
	nowFunc          func() time.Time

	cacheHits         atomic.Int64
	cacheNegativeHits atomic.Int64
	cacheMisses       atomic.Int64
}

// NewLinkService constructs a LinkService.
func NewLinkService(repo repository.LinkRepository, idGen *idgen.Snowflake, baseURL string, opts ...Option) *LinkService {
	s := &LinkService{
		repo:             repo,
		cacheTTL:         24 * time.Hour,
		negativeCacheTTL: 5 * time.Minute,
		idGen:            idGen,
		baseURL:          strings.TrimRight(baseURL, "/"),
		logger:           slog.Default(),
		nowFunc:          func() time.Time { return time.Now().UTC() },
	}
	for _, opt := range opts {
		opt(s)
	}
	return s
}

// CreateLink validates input, generates a Snowflake ID & Base62 short code, persists to Postgres,
// and pre-warms Redis so initial traffic hits cache immediately.
func (s *LinkService) CreateLink(ctx context.Context, req model.CreateLinkRequest) (*model.CreateLinkResponse, error) {
	longURL := strings.TrimSpace(req.LongURL)
	if err := validateLongURL(longURL); err != nil {
		return nil, err
	}

	var expiresAt *time.Time
	if req.ExpiresInHours != nil {
		hours := *req.ExpiresInHours
		if hours < 1 || hours > 87600 {
			return nil, ErrInvalidExpiry
		}
		t := s.nowFunc().Add(time.Duration(hours) * time.Hour).Truncate(time.Second)
		expiresAt = &t
	}

	id, generatedCode, err := s.idGen.NextCode()
	if err != nil {
		return nil, fmt.Errorf("generate id: %w", err)
	}

	shortCode := generatedCode
	if alias := strings.TrimSpace(req.CustomAlias); alias != "" {
		if err := validateCustomAlias(alias); err != nil {
			return nil, err
		}
		shortCode = alias
	}

	link := &model.Link{
		ID:        id,
		ShortCode: shortCode,
		LongURL:   longURL,
		ExpiresAt: expiresAt,
		IsActive:  true,
	}

	if err := s.repo.Create(ctx, link); err != nil {
		if errors.Is(err, repository.ErrDuplicateAlias) {
			return nil, ErrAliasTaken
		}
		return nil, err
	}

	// Pre-warm Redis cache so the first burst of clicks avoids PostgreSQL.
	if s.cache != nil {
		ttl := s.effectiveTTL(link.ExpiresAt)
		if ttl > 0 {
			if err := s.cache.Set(ctx, link.ShortCode, link.LongURL, ttl); err != nil {
				s.logger.Warn("failed to pre-warm redis cache", "short_code", link.ShortCode, "error", err)
			}
		}
	}

	return &model.CreateLinkResponse{
		ShortCode: link.ShortCode,
		ShortURL:  fmt.Sprintf("%s/%s", s.baseURL, link.ShortCode),
		LongURL:   link.LongURL,
		ExpiresAt: link.ExpiresAt,
	}, nil
}

// ResolveLink looks up a short code using Redis Cache-Aside with negative caching,
// falling back to PostgreSQL on cache miss.
func (s *LinkService) ResolveLink(ctx context.Context, shortCode string) (string, error) {
	shortCode = strings.TrimSpace(shortCode)
	if shortCode == "" {
		return "", ErrLinkNotFound
	}

	if s.cache != nil {
		cachedURL, status, err := s.cache.Get(ctx, shortCode)
		if err != nil {
			s.logger.Warn("redis cache get failed; falling back to postgres", "short_code", shortCode, "error", err)
		} else {
			switch status {
			case cache.StatusHit:
				s.cacheHits.Add(1)
				s.metrics.IncCacheHit("positive")
				return cachedURL, nil
			case cache.StatusNegativeHit:
				s.cacheNegativeHits.Add(1)
				s.metrics.IncCacheHit("negative")
				return "", ErrLinkNotFound
			}
		}
		s.cacheMisses.Add(1)
		s.metrics.IncCacheMiss()
	}

	link, err := s.repo.GetByShortCode(ctx, shortCode)
	if err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			if s.cache != nil {
				if cerr := s.cache.SetNegative(ctx, shortCode, s.negativeCacheTTL); cerr != nil {
					s.logger.Warn("failed to set negative cache entry", "short_code", shortCode, "error", cerr)
				}
			}
			return "", ErrLinkNotFound
		}
		return "", err
	}

	if !link.IsActive {
		if s.cache != nil {
			_ = s.cache.SetNegative(ctx, shortCode, s.negativeCacheTTL)
		}
		return "", ErrLinkNotFound
	}

	if link.ExpiresAt != nil && !s.nowFunc().Before(*link.ExpiresAt) {
		return "", ErrLinkExpired
	}

	if s.cache != nil {
		ttl := s.effectiveTTL(link.ExpiresAt)
		if ttl > 0 {
			if cerr := s.cache.Set(ctx, shortCode, link.LongURL, ttl); cerr != nil {
				s.logger.Warn("failed to populate redis cache", "short_code", shortCode, "error", cerr)
			}
		}
	}

	return link.LongURL, nil
}

// CacheStats returns a snapshot of cache-aside hits, negative hits, misses, and hit ratio.
func (s *LinkService) CacheStats() CacheStats {
	hits := s.cacheHits.Load()
	negHits := s.cacheNegativeHits.Load()
	misses := s.cacheMisses.Load()
	total := hits + negHits + misses
	var ratio float64
	if total > 0 {
		ratio = float64(hits+negHits) / float64(total)
	}
	return CacheStats{
		Hits:         hits,
		NegativeHits: negHits,
		Misses:       misses,
		HitRatio:     ratio,
	}
}

// HealthCheck verifies PostgreSQL and Redis readiness.
func (s *LinkService) HealthCheck(ctx context.Context) error {
	if err := s.repo.Ping(ctx); err != nil {
		return fmt.Errorf("postgres: %w", err)
	}
	if s.cache != nil {
		if err := s.cache.Ping(ctx); err != nil {
			return fmt.Errorf("redis: %w", err)
		}
	}
	return nil
}

func (s *LinkService) effectiveTTL(expiresAt *time.Time) time.Duration {
	ttl := s.cacheTTL
	if expiresAt != nil {
		remaining := expiresAt.Sub(s.nowFunc())
		if remaining <= 0 {
			return 0
		}
		if remaining < ttl {
			ttl = remaining
		}
	}
	return ttl
}

func validateLongURL(raw string) error {
	if raw == "" {
		return ErrInvalidURL
	}
	u, err := url.ParseRequestURI(raw)
	if err != nil {
		return ErrInvalidURL
	}
	if (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return ErrInvalidURL
	}
	return nil
}

func validateCustomAlias(alias string) error {
	if !validAliasPattern.MatchString(alias) {
		return ErrInvalidAlias
	}
	if _, reserved := reservedAliases[strings.ToLower(alias)]; reserved {
		return ErrReservedAlias
	}
	return nil
}
