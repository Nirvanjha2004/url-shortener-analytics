# Metrics, Benchmarks & Observability Guide

This document catalogs all **measured performance benchmarks**, **Prometheus metrics**, **PromQL queries**, **SLOs**, and **reproduction commands** for the URL Shortener & Click Analytics Platform.

---

## 1. Verified Performance Benchmarks

Measured locally against Dockerized PostgreSQL 16, Redis 7, and MinIO S3 (reproducible via `cmd/bench-cache` and `cmd/e2e-analytics`):

| Metric | Baseline (No Cache) | With Redis Cache-Aside | Target / SLO |
| :--- | :--- | :--- | :--- |
| **Redirect p50 Latency** | `0.904 ms` | **`0.752 ms`** | `< 3 ms` |
| **Redirect p95 Latency** | `1.556 ms` | **`1.247 ms`** | **`< 8 ms`** |
| **Redirect p99 Latency** | `2.198 ms` | **`1.654 ms`** | `< 15 ms` |
| **Negative Cache (404 Bot Shield) p95** | Hits PostgreSQL every time | **`1.521 ms`** (49/50 blocked from DB) | `>= 90%` shielded |
| **Overall Redis Cache-Hit Ratio** | `0%` | **`99.64%`** (`499` positive + `49` negative / `550` total) | `>= 93%` |
| **Sustained Redirect Throughput** | — | **`3,692 RPS`** (2,000 redirects in `542 ms`) | `>= 3,500 RPS` |
| **Async ETL Batch Flush Time (500 events)** | — | **`53 ms – 88 ms`** (Postgres bulk UPSERT + S3 `.jsonl.gz` in parallel) | `< 5,000 ms` |
| **End-to-End Analytics Accuracy** | — | **`2,000 / 2,000` (100%)** aggregated + `4` `.jsonl.gz` files in `< 1 s` | `0%` event loss |
| **Container Image Size (`distroless`)** | — | **`28.9 MB`** (`redirect-api`), **`33.1 MB`** (`analytics-worker`) | `~20–35 MB` |

---

## 2. Prometheus Metrics Catalog

Both services expose Prometheus-formatted metrics using an isolated registry in [`internal/metrics/metrics.go`](../internal/metrics/metrics.go):

- **`redirect-api`:** `GET http://<host>:8080/metrics`
- **`analytics-worker`:** `GET http://<host>:9091/metrics`

### Redirect & Cache Metrics (`redirect-api`)

| Metric Name | Type | Labels | Buckets / Unit | Description |
| :--- | :--- | :--- | :--- | :--- |
| `redirect_latency_seconds` | Histogram | `status` (`302`, `404`, `410`, `500`) | `0.0005, 0.001, 0.002, 0.005, 0.008, 0.015, 0.03, 0.05, 0.1, 0.25` (seconds) | Latency distribution of `GET /{short_code}` redirects. |
| `redirect_requests_total` | Counter | `status` (`302`, `404`, `410`, `500`) | count | Total redirect requests handled, partitioned by HTTP status code. |
| `redis_cache_hits_total` | Counter | `type` (`positive`, `negative`) | count | Total Redis cache hits (`positive` = valid link, `negative` = cached 404 sentinel). |
| `redis_cache_misses_total` | Counter | *(none)* | count | Total Redis cache misses that fell back to PostgreSQL. |

### Analytics ETL Metrics (`analytics-worker`)

| Metric Name | Type | Labels | Buckets / Unit | Description |
| :--- | :--- | :--- | :--- | :--- |
| `etl_events_processed_total` | Counter | *(none)* | count | Total click events aggregated into PostgreSQL `click_stats_hourly` and archived to S3. |
| `etl_batches_flushed_total` | Counter | *(none)* | count | Total ETL batches flushed and acknowledged (`XACK`) successfully. |
| `etl_flush_duration_seconds` | Histogram | *(none)* | `0.01, 0.025, 0.05, 0.1, 0.25, 0.5, 1.0, 2.5, 5.0` (seconds) | Duration of parallel PostgreSQL bulk `UPSERT` + S3 gzip upload per batch. |

---

## 3. Runtime Health & Cache Snapshot (`GET /healthz`)

`redirect-api` also returns a live JSON cache summary on `GET /healthz` (used by Kubernetes readiness/liveness probes):

```json
{
  "status": "ok",
  "cache": {
    "hits": 499,
    "negative_hits": 49,
    "misses": 2,
    "hit_ratio": 0.9963636363636363
  }
}
```

---

## 4. Key PromQL Queries & Recommended Alerts

Pre-configured in [`monitoring/prometheus.yml`](../monitoring/prometheus.yml) and [`monitoring/grafana-dashboard.json`](../monitoring/grafana-dashboard.json):

| Dashboard Panel / Check | PromQL Expression | Alert Threshold |
| :--- | :--- | :--- |
| **Redirect RPS** | `sum(rate(redirect_requests_total[1m]))` | Informational |
| **Redirect p95 Latency (ms)** | `histogram_quantile(0.95, sum(rate(redirect_latency_seconds_bucket[1m])) by (le)) * 1000` | Warn `> 8 ms` for 5m |
| **Redirect 5xx Error Rate (%)** | `(sum(rate(redirect_requests_total{status="500"}[5m])) / sum(rate(redirect_requests_total[5m]))) * 100` | Page `> 0.1%` for 2m |
| **Redis Cache-Hit Ratio (%)** | `(sum(redis_cache_hits_total) / (sum(redis_cache_hits_total) + redis_cache_misses_total)) * 100` | Warn `< 90%` for 5m |
| **ETL Events Processed / min** | `rate(etl_events_processed_total[1m]) * 60` | Warn `== 0` while redirect RPS `> 10` |
| **ETL Batch Flush p95 (s)** | `histogram_quantile(0.95, rate(etl_flush_duration_seconds_bucket[5m]))` | Warn `> 2.5 s` for 5m |

---

## 5. How to Reproduce All Benchmarks

```bash
# 1. Start local PostgreSQL, Redis & MinIO
docker compose up -d

# 2. Run before vs. after Redis Cache-Aside & negative caching benchmark
go run ./cmd/bench-cache

# 3. Run 2,000-click live E2E pipeline test (start redirect-api & analytics-worker first)
go run ./cmd/redirect-api &
go run ./cmd/analytics-worker &
go run ./cmd/e2e-analytics

# 4. Inspect live Prometheus metrics
curl http://localhost:8080/metrics
curl http://localhost:9091/metrics

# 5. Run k6 Zipf/Pareto 80/20 load test (3,500 RPS target, <8ms p95 threshold)
k6 run -e BASE_URL=http://localhost:8080 loadtest/redirect_zipf.js
```
