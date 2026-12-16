package metrics

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestPrometheusMetricsExposed(t *testing.T) {
	m := NewRegistry()
	m.ObserveRedirect("302", 4*time.Millisecond)
	m.IncCacheHit("positive")
	m.IncCacheHit("negative")
	m.IncCacheMiss()
	m.RecordETLBatch(500, 75*time.Millisecond)

	req := httptest.NewRequest(http.MethodGet, "/metrics", nil)
	rec := httptest.NewRecorder()
	m.Handler().ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 OK from /metrics, got %d", rec.Code)
	}

	body := rec.Body.String()
	expected := []string{
		"redirect_latency_seconds_bucket",
		`redirect_requests_total{status="302"} 1`,
		`redis_cache_hits_total{type="positive"} 1`,
		`redis_cache_hits_total{type="negative"} 1`,
		"redis_cache_misses_total 1",
		"etl_events_processed_total 500",
		"etl_batches_flushed_total 1",
		"etl_flush_duration_seconds_bucket",
	}
	for _, want := range expected {
		if !strings.Contains(body, want) {
			t.Errorf("metrics output missing %q", want)
		}
	}
}
