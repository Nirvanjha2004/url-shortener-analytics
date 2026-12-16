package analytics

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// AnalyticsQuerier reads aggregated click analytics for a short link.
type AnalyticsQuerier interface {
	GetLinkAnalytics(ctx context.Context, shortCode string, from, to time.Time) (*AnalyticsResponse, error)
}

// PostgresStatsRepository implements StatsStore and AnalyticsQuerier against PostgreSQL.
type PostgresStatsRepository struct {
	pool *pgxpool.Pool
}

// NewPostgresStatsRepository creates a PostgresStatsRepository.
func NewPostgresStatsRepository(pool *pgxpool.Pool) *PostgresStatsRepository {
	return &PostgresStatsRepository{pool: pool}
}

// BulkUpsertHourlyStats executes a single-query unnest UPSERT into click_stats_hourly.
func (r *PostgresStatsRepository) BulkUpsertHourlyStats(ctx context.Context, rows []HourlyStatRow) error {
	if len(rows) == 0 {
		return nil
	}

	codes := make([]string, len(rows))
	hours := make([]time.Time, len(rows))
	devices := make([]string, len(rows))
	countries := make([]string, len(rows))
	referrers := make([]string, len(rows))
	counts := make([]int64, len(rows))

	for i, row := range rows {
		codes[i] = row.ShortCode
		hours[i] = row.HourBucket
		devices[i] = row.DeviceType
		countries[i] = row.CountryCode
		referrers[i] = row.ReferrerDomain
		counts[i] = row.ClickCount
	}

	const query = `
INSERT INTO click_stats_hourly (
    short_code, hour_bucket, device_type, country_code, referrer_domain, click_count
)
SELECT * FROM unnest(
    $1::varchar[],
    $2::timestamptz[],
    $3::varchar[],
    $4::varchar[],
    $5::varchar[],
    $6::bigint[]
)
ON CONFLICT (short_code, hour_bucket, device_type, country_code, referrer_domain)
DO UPDATE SET click_count = click_stats_hourly.click_count + EXCLUDED.click_count
`
	if _, err := r.pool.Exec(ctx, query, codes, hours, devices, countries, referrers, counts); err != nil {
		return fmt.Errorf("bulk upsert click_stats_hourly: %w", err)
	}
	return nil
}

// GetLinkAnalytics queries pre-aggregated hourly stats for a short code in [from, to].
func (r *PostgresStatsRepository) GetLinkAnalytics(ctx context.Context, shortCode string, from, to time.Time) (*AnalyticsResponse, error) {
	const query = `
SELECT hour_bucket, device_type, referrer_domain, click_count
FROM click_stats_hourly
WHERE short_code = $1
  AND hour_bucket >= $2
  AND hour_bucket <= $3
ORDER BY hour_bucket ASC
`
	rows, err := r.pool.Query(ctx, query, shortCode, from.UTC(), to.UTC())
	if err != nil {
		return nil, fmt.Errorf("query click_stats_hourly: %w", err)
	}
	defer rows.Close()

	resp := &AnalyticsResponse{
		ShortCode:    shortCode,
		ByDevice:     make(map[string]int64),
		TopReferrers: make(map[string]int64),
		HourlySeries: make([]HourlyPoint, 0),
	}

	hourlyTotals := make(map[time.Time]int64)
	hourlyOrder := make([]time.Time, 0)

	for rows.Next() {
		var (
			hour     time.Time
			device   string
			referrer string
			count    int64
		)
		if err := rows.Scan(&hour, &device, &referrer, &count); err != nil {
			return nil, fmt.Errorf("scan click_stats_hourly: %w", err)
		}
		hour = hour.UTC()
		resp.TotalClicks += count
		resp.ByDevice[device] += count
		resp.TopReferrers[referrer] += count
		if _, exists := hourlyTotals[hour]; !exists {
			hourlyOrder = append(hourlyOrder, hour)
		}
		hourlyTotals[hour] += count
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate click_stats_hourly: %w", err)
	}

	for _, h := range hourlyOrder {
		resp.HourlySeries = append(resp.HourlySeries, HourlyPoint{
			Hour:   h,
			Clicks: hourlyTotals[h],
		})
	}
	return resp, nil
}
