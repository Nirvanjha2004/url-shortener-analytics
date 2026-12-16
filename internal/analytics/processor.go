package analytics

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"fmt"
	"sync"
	"time"
)

// StatsStore performs bulk hourly upserts into PostgreSQL.
type StatsStore interface {
	BulkUpsertHourlyStats(ctx context.Context, rows []HourlyStatRow) error
}

// ObjectArchiver uploads gzip-compressed raw click batches to S3 / MinIO.
type ObjectArchiver interface {
	PutGzipObject(ctx context.Context, key string, data []byte) error
}

// AggregateHourly groups raw ClickEvents into hourly buckets ready for PostgreSQL UPSERT.
func AggregateHourly(events []ClickEvent) []HourlyStatRow {
	type bucketKey struct {
		shortCode      string
		hourBucket     time.Time
		deviceType     string
		countryCode    string
		referrerDomain string
	}

	counts := make(map[bucketKey]int64, len(events))
	for _, ev := range events {
		device, _ := ParseUserAgent(ev.UserAgent)
		refDomain := ParseReferrerDomain(ev.Referrer)
		country := ev.CountryCode
		if country == "" {
			country = "XX"
		}
		ts := ev.Timestamp.UTC()
		if ts.IsZero() {
			ts = time.Now().UTC()
		}
		key := bucketKey{
			shortCode:      ev.ShortCode,
			hourBucket:     ts.Truncate(time.Hour),
			deviceType:     device,
			countryCode:    country,
			referrerDomain: refDomain,
		}
		counts[key]++
	}

	rows := make([]HourlyStatRow, 0, len(counts))
	for k, c := range counts {
		rows = append(rows, HourlyStatRow{
			ShortCode:      k.shortCode,
			HourBucket:     k.hourBucket,
			DeviceType:     k.deviceType,
			CountryCode:    k.countryCode,
			ReferrerDomain: k.referrerDomain,
			ClickCount:     c,
		})
	}
	return rows
}

// EncodeJSONLGzip serializes ClickEvents as newline-delimited JSON and compresses with gzip.
func EncodeJSONLGzip(events []ClickEvent) ([]byte, error) {
	var buf bytes.Buffer
	gw := gzip.NewWriter(&buf)
	enc := json.NewEncoder(gw)
	for _, ev := range events {
		if err := enc.Encode(ev); err != nil {
			_ = gw.Close()
			return nil, fmt.Errorf("encode click event: %w", err)
		}
	}
	if err := gw.Close(); err != nil {
		return nil, fmt.Errorf("close gzip writer: %w", err)
	}
	return buf.Bytes(), nil
}

// BuildS3Key builds the date/hour-partitioned S3 object key:
// clicks/dt=YYYY-MM-DD/hour=HH/batch_<batchID>.jsonl.gz
func BuildS3Key(ts time.Time, batchID string) string {
	u := ts.UTC()
	return fmt.Sprintf("clicks/dt=%s/hour=%02d/batch_%s.jsonl.gz",
		u.Format("2006-01-02"), u.Hour(), batchID)
}

// BatchProcessor executes Postgres hourly aggregation and S3 data lake archival in parallel.
type BatchProcessor struct {
	store    StatsStore
	archiver ObjectArchiver
	nowFunc  func() time.Time
}

// NewBatchProcessor creates a BatchProcessor.
func NewBatchProcessor(store StatsStore, archiver ObjectArchiver) *BatchProcessor {
	return &BatchProcessor{
		store:    store,
		archiver: archiver,
		nowFunc:  func() time.Time { return time.Now().UTC() },
	}
}

// ProcessBatch aggregates events into Postgres and archives raw gzipped JSONL to S3 in parallel.
// If either sink fails, an error is returned so the Redis consumer group does NOT acknowledge the batch.
func (p *BatchProcessor) ProcessBatch(ctx context.Context, events []ClickEvent) error {
	if len(events) == 0 {
		return nil
	}

	rows := AggregateHourly(events)
	gzData, err := EncodeJSONLGzip(events)
	if err != nil {
		return err
	}

	now := p.nowFunc()
	batchID := fmt.Sprintf("%d", now.UnixNano())
	s3Key := BuildS3Key(now, batchID)

	var (
		wg         sync.WaitGroup
		pgErr      error
		s3Err      error
	)

	wg.Add(2)
	go func() {
		defer wg.Done()
		pgErr = p.store.BulkUpsertHourlyStats(ctx, rows)
	}()
	go func() {
		defer wg.Done()
		s3Err = p.archiver.PutGzipObject(ctx, s3Key, gzData)
	}()
	wg.Wait()

	if pgErr != nil {
		return fmt.Errorf("postgres upsert: %w", pgErr)
	}
	if s3Err != nil {
		return fmt.Errorf("s3 archival: %w", s3Err)
	}
	return nil
}
