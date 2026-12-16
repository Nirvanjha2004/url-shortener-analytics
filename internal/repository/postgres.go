package repository

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Nirvanjha2004/url-shortener-analytics/internal/model"
)

var (
	ErrNotFound       = errors.New("link not found")
	ErrDuplicateAlias = errors.New("short code already exists")
)

// LinkRepository defines persistence operations for shortened links.
type LinkRepository interface {
	Create(ctx context.Context, link *model.Link) error
	GetByShortCode(ctx context.Context, shortCode string) (*model.Link, error)
	Ping(ctx context.Context) error
}

// PostgresLinkRepository implements LinkRepository backed by PostgreSQL.
type PostgresLinkRepository struct {
	pool *pgxpool.Pool
}

// NewPostgresLinkRepository creates a repository using an existing connection pool.
func NewPostgresLinkRepository(pool *pgxpool.Pool) *PostgresLinkRepository {
	return &PostgresLinkRepository{pool: pool}
}

// EnsureSchema creates required tables and indexes if they do not already exist.
func (r *PostgresLinkRepository) EnsureSchema(ctx context.Context) error {
	const ddl = `
CREATE TABLE IF NOT EXISTS links (
    id          BIGINT PRIMARY KEY,
    short_code  VARCHAR(32) NOT NULL UNIQUE,
    long_url    TEXT NOT NULL,
    expires_at  TIMESTAMPTZ,
    is_active   BOOLEAN NOT NULL DEFAULT TRUE,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_links_short_code_active
    ON links (short_code)
    WHERE is_active = TRUE;

CREATE TABLE IF NOT EXISTS click_stats_hourly (
    short_code      VARCHAR(32) NOT NULL,
    hour_bucket     TIMESTAMPTZ NOT NULL,
    device_type     VARCHAR(32) NOT NULL DEFAULT 'unknown',
    country_code    VARCHAR(8)  NOT NULL DEFAULT 'XX',
    referrer_domain VARCHAR(255) NOT NULL DEFAULT 'direct',
    click_count     BIGINT NOT NULL DEFAULT 0,
    PRIMARY KEY (short_code, hour_bucket, device_type, country_code, referrer_domain)
);

CREATE INDEX IF NOT EXISTS idx_click_stats_hourly_code_hour
    ON click_stats_hourly (short_code, hour_bucket DESC);
`
	if _, err := r.pool.Exec(ctx, ddl); err != nil {
		return fmt.Errorf("ensure schema: %w", err)
	}
	return nil
}

// Create inserts a new shortened link into PostgreSQL.
func (r *PostgresLinkRepository) Create(ctx context.Context, link *model.Link) error {
	const query = `
INSERT INTO links (id, short_code, long_url, expires_at, is_active)
VALUES ($1, $2, $3, $4, $5)
RETURNING created_at
`
	err := r.pool.QueryRow(
		ctx,
		query,
		link.ID,
		link.ShortCode,
		link.LongURL,
		link.ExpiresAt,
		link.IsActive,
	).Scan(&link.CreatedAt)
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return ErrDuplicateAlias
		}
		return fmt.Errorf("insert link: %w", err)
	}
	return nil
}

// GetByShortCode retrieves a link by its short code.
func (r *PostgresLinkRepository) GetByShortCode(ctx context.Context, shortCode string) (*model.Link, error) {
	const query = `
SELECT id, short_code, long_url, expires_at, is_active, created_at
FROM links
WHERE short_code = $1
`
	var link model.Link
	err := r.pool.QueryRow(ctx, query, shortCode).Scan(
		&link.ID,
		&link.ShortCode,
		&link.LongURL,
		&link.ExpiresAt,
		&link.IsActive,
		&link.CreatedAt,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, fmt.Errorf("query link by short_code: %w", err)
	}
	return &link, nil
}

// Ping verifies database connectivity.
func (r *PostgresLinkRepository) Ping(ctx context.Context) error {
	return r.pool.Ping(ctx)
}
