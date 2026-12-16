package metrics

import (
	"net/http"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promhttp"
)

// Registry holds all Prometheus metrics for redirect-api and analytics-worker.
type Registry struct {
	reg                *prometheus.Registry
	redirectLatency    *prometheus.HistogramVec
	redirectRequests   *prometheus.CounterVec
	redisCacheHits     *prometheus.CounterVec
	redisCacheMisses   prometheus.Counter
	etlEventsProcessed prometheus.Counter
	etlBatchesFlushed  prometheus.Counter
	etlFlushDuration   prometheus.Histogram
}

// NewRegistry initializes an isolated Prometheus registry with all application metrics.
func NewRegistry() *Registry {
	reg := prometheus.NewRegistry()

	m := &Registry{
		reg: reg,
		redirectLatency: prometheus.NewHistogramVec(
			prometheus.HistogramOpts{
				Name:    "redirect_latency_seconds",
				Help:    "Latency distribution of GET /{short_code} redirects in seconds.",
				Buckets: []float64{0.0005, 0.001, 0.002, 0.005, 0.008, 0.015, 0.03, 0.05, 0.1, 0.25},
			},
			[]string{"status"},
		),
		redirectRequests: prometheus.NewCounterVec(
			prometheus.CounterOpts{
				Name: "redirect_requests_total",
				Help: "Total redirect requests handled, partitioned by HTTP status code.",
			},
			[]string{"status"},
		),
		redisCacheHits: prometheus.NewCounterVec(
			prometheus.CounterOpts{
				Name: "redis_cache_hits_total",
				Help: "Total Redis cache hits partitioned by type (positive or negative).",
			},
			[]string{"type"},
		),
		redisCacheMisses: prometheus.NewCounter(
			prometheus.CounterOpts{
				Name: "redis_cache_misses_total",
				Help: "Total Redis cache misses that fell back to PostgreSQL.",
			},
		),
		etlEventsProcessed: prometheus.NewCounter(
			prometheus.CounterOpts{
				Name: "etl_events_processed_total",
				Help: "Total click events aggregated to PostgreSQL and archived to S3.",
			},
		),
		etlBatchesFlushed: prometheus.NewCounter(
			prometheus.CounterOpts{
				Name: "etl_batches_flushed_total",
				Help: "Total ETL batches flushed successfully.",
			},
		),
		etlFlushDuration: prometheus.NewHistogram(
			prometheus.HistogramOpts{
				Name:    "etl_flush_duration_seconds",
				Help:    "Duration of parallel Postgres upsert + S3 archival batch flushes.",
				Buckets: []float64{0.01, 0.025, 0.05, 0.1, 0.25, 0.5, 1.0, 2.5, 5.0},
			},
		),
	}

	reg.MustRegister(
		m.redirectLatency,
		m.redirectRequests,
		m.redisCacheHits,
		m.redisCacheMisses,
		m.etlEventsProcessed,
		m.etlBatchesFlushed,
		m.etlFlushDuration,
	)

	return m
}

// ObserveRedirect records redirect latency and increments redirect_requests_total.
func (m *Registry) ObserveRedirect(status string, dur time.Duration) {
	if m == nil {
		return
	}
	m.redirectRequests.WithLabelValues(status).Inc()
	m.redirectLatency.WithLabelValues(status).Observe(dur.Seconds())
}

// IncCacheHit increments redis_cache_hits_total for type ("positive" or "negative").
func (m *Registry) IncCacheHit(hitType string) {
	if m == nil {
		return
	}
	m.redisCacheHits.WithLabelValues(hitType).Inc()
}

// IncCacheMiss increments redis_cache_misses_total.
func (m *Registry) IncCacheMiss() {
	if m == nil {
		return
	}
	m.redisCacheMisses.Inc()
}

// RecordETLBatch records a completed ETL batch flush.
func (m *Registry) RecordETLBatch(eventCount int, dur time.Duration) {
	if m == nil {
		return
	}
	m.etlEventsProcessed.Add(float64(eventCount))
	m.etlBatchesFlushed.Inc()
	m.etlFlushDuration.Observe(dur.Seconds())
}

// Handler returns the Prometheus HTTP scrape handler for /metrics.
func (m *Registry) Handler() http.Handler {
	return promhttp.HandlerFor(m.reg, promhttp.HandlerOpts{})
}
