package analytics

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"testing"
	"time"
)

type mockStatsStore struct {
	rows []HourlyStatRow
	err  error
}

func (m *mockStatsStore) BulkUpsertHourlyStats(_ context.Context, rows []HourlyStatRow) error {
	if m.err != nil {
		return m.err
	}
	m.rows = append(m.rows, rows...)
	return nil
}

type mockArchiver struct {
	keys    []string
	payload [][]byte
	err     error
}

func (m *mockArchiver) PutGzipObject(_ context.Context, key string, data []byte) error {
	if m.err != nil {
		return m.err
	}
	m.keys = append(m.keys, key)
	m.payload = append(m.payload, data)
	return nil
}

func TestAggregateHourlyAndGzipEncode(t *testing.T) {
	t1 := time.Date(2026, 12, 16, 18, 12, 5, 0, time.UTC)
	t2 := time.Date(2026, 12, 16, 18, 45, 0, 0, time.UTC)
	t3 := time.Date(2026, 12, 16, 19, 1, 0, 0, time.UTC)

	events := []ClickEvent{
		{ShortCode: "7Kx9P2", Timestamp: t1, UserAgent: "iPhone Mobile Safari", Referrer: "https://www.linkedin.com/feed", CountryCode: "IN"},
		{ShortCode: "7Kx9P2", Timestamp: t2, UserAgent: "Android Mobile Chrome", Referrer: "https://linkedin.com/jobs", CountryCode: "IN"},
		{ShortCode: "7Kx9P2", Timestamp: t3, UserAgent: "Windows NT 10.0 Chrome", Referrer: "", CountryCode: "US"},
	}

	rows := AggregateHourly(events)
	if len(rows) != 2 {
		t.Fatalf("expected 2 aggregated buckets, got %d: %+v", len(rows), rows)
	}

	var foundMobileLinkedIn, foundDesktopDirect bool
	for _, r := range rows {
		if r.HourBucket.Equal(time.Date(2026, 12, 16, 18, 0, 0, 0, time.UTC)) &&
			r.DeviceType == "mobile" && r.ReferrerDomain == "linkedin.com" && r.ClickCount == 2 {
			foundMobileLinkedIn = true
		}
		if r.HourBucket.Equal(time.Date(2026, 12, 16, 19, 0, 0, 0, time.UTC)) &&
			r.DeviceType == "desktop" && r.ReferrerDomain == "direct" && r.ClickCount == 1 {
			foundDesktopDirect = true
		}
	}
	if !foundMobileLinkedIn || !foundDesktopDirect {
		t.Fatalf("unexpected aggregation result: %+v", rows)
	}

	// Verify gzipped JSONL encoding round-trip
	gzBytes, err := EncodeJSONLGzip(events)
	if err != nil {
		t.Fatalf("EncodeJSONLGzip: %v", err)
	}
	gr, err := gzip.NewReader(bytes.NewReader(gzBytes))
	if err != nil {
		t.Fatalf("gzip.NewReader: %v", err)
	}
	defer gr.Close()
	raw, err := io.ReadAll(gr)
	if err != nil {
		t.Fatalf("read gunzipped: %v", err)
	}
	lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
	if len(lines) != 3 {
		t.Fatalf("expected 3 JSONL lines, got %d", len(lines))
	}
	var decoded ClickEvent
	if err := json.Unmarshal([]byte(lines[0]), &decoded); err != nil {
		t.Fatalf("unmarshal line 0: %v", err)
	}
	if decoded.ShortCode != "7Kx9P2" {
		t.Fatalf("unexpected decoded short_code: %q", decoded.ShortCode)
	}
}

func TestBuildS3KeyFormat(t *testing.T) {
	ts := time.Date(2026, 12, 16, 18, 30, 0, 0, time.UTC)
	got := BuildS3Key(ts, "01J9Z4K2")
	want := "clicks/dt=2026-12-16/hour=18/batch_01J9Z4K2.jsonl.gz"
	if got != want {
		t.Fatalf("BuildS3Key = %q, want %q", got, want)
	}
}

func TestBatchProcessorRunsBothSinksAndFailsIfEitherFails(t *testing.T) {
	store := &mockStatsStore{}
	archiver := &mockArchiver{}
	proc := NewBatchProcessor(store, archiver)

	events := []ClickEvent{
		{ShortCode: "abc123", Timestamp: time.Date(2026, 12, 16, 18, 5, 0, 0, time.UTC), UserAgent: "iPhone Mobile", Referrer: "https://x.com/test"},
	}

	if err := proc.ProcessBatch(context.Background(), events); err != nil {
		t.Fatalf("ProcessBatch failed: %v", err)
	}
	if len(store.rows) != 1 || len(archiver.keys) != 1 {
		t.Fatalf("expected both Postgres and S3 to receive batch, got rows=%d keys=%d", len(store.rows), len(archiver.keys))
	}

	// If S3 fails, ProcessBatch must return an error so consumer does not XACK.
	failingArchiver := &mockArchiver{err: errors.New("s3 timeout")}
	procFail := NewBatchProcessor(&mockStatsStore{}, failingArchiver)
	if err := procFail.ProcessBatch(context.Background(), events); err == nil {
		t.Fatal("expected error when S3 archiver fails")
	}
}
