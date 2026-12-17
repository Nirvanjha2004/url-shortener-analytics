# High-Throughput URL Shortener & Click Analytics Platform

A production-style **Go microservices** URL shortener and **async click analytics data pipeline** backed by **PostgreSQL**, **Redis (Cache-Aside + Streams + Lua Rate Limiting)**, **AWS S3 / MinIO**, **Terraform**, **Ansible**, **Kubernetes (K3s)**, **Prometheus/Grafana**, and **GitHub Actions CI/CD**.

See [`PRD.md`](./PRD.md), [`architecture.png`](./architecture.png), [`docs/METRICS.md`](./docs/METRICS.md), and [`CHANGELOG.md`](./CHANGELOG.md) for the full design, Prometheus metrics catalog, and engineering log.

![Architecture Preview](./architecture.png)

---

## Verified Local Benchmarks & Metrics

| Metric | Measured Result | How Verified |
| :--- | :--- | :--- |
| **Cached Redirect Latency** | **0.75ms p50 / 1.25ms p95 / 1.65ms p99** | `go run ./cmd/bench-cache` (500 repeat lookups vs. Postgres baseline) |
| **Redis Cache-Hit Ratio** | **99.64%** (incl. negative caching for 404s) | `cmd/bench-cache` (`499` hits, `49` negative hits, `2` misses) |
| **Redirect Throughput + Async ETL** | **3,692 RPS** (2,000 clicks in 542ms) | `go run ./cmd/e2e-analytics` against live `redirect-api` + `analytics-worker` |
| **ETL Accuracy & S3 Archival** | **2,000 / 2,000** clicks aggregated + **4 `.jsonl.gz`** files archived in `<1s` | Verified via `GET /api/v1/links/{code}/analytics` and MinIO `s3://.../clicks/dt=.../hour=.../` |
| **Container Image Sizes** | **`redirect-api`: 28.9 MB** / **`analytics-worker`: 33.1 MB** | Multi-stage `golang:1.26-alpine` → `gcr.io/distroless/static-debian12:nonroot` |
| **Automated TDD Test Suite** | **7/7 packages passing** (`idgen`, `service`, `handler`, `analytics`, `metrics`, `infra`, `k8s`) | `go test -v ./...` |

> For the full **Prometheus Metrics Catalog** (`redirect_latency_seconds`, `redirect_requests_total`, `redis_cache_hits_total`, `redis_cache_misses_total`, `etl_events_processed_total`, `etl_batches_flushed_total`, `etl_flush_duration_seconds`), PromQL queries, SLOs, and reproduction commands, see [`docs/METRICS.md`](./docs/METRICS.md).

---

## Project Structure

```text
.
├── .github/workflows/ci-cd.yml   # Go tests, golangci-lint, Terraform validate, Trivy scan, GHCR & K3s rollout
├── cmd/
│   ├── redirect-api/             # Link creation, cached 302 redirects, analytics API & /metrics
│   ├── analytics-worker/         # Redis Streams consumer group -> Postgres bulk UPSERT + S3 .jsonl.gz ETL
│   ├── bench-cache/              # Before vs. after Redis Cache-Aside latency benchmark
│   └── e2e-analytics/            # Live 2,000-click E2E verification against Postgres, Redis & MinIO
├── internal/
│   ├── analytics/                # UA/referrer parser, non-blocking emitter, Redis Streams, Postgres & S3 archiver
│   ├── cache/                    # Redis Cache-Aside (24h TTL) & negative caching (5m TTL)
│   ├── config/                   # Environment-based configuration
│   ├── handler/                  # HTTP handlers, IP rate limiting & Prometheus instrumentation
│   ├── idgen/                    # Thread-safe 64-bit Snowflake ID & Base62 encoder
│   ├── metrics/                  # Prometheus registry & /metrics handler
│   ├── model/                    # Domain & API structs
│   ├── ratelimit/                # Atomic Redis Lua fixed-window IP rate limiter
│   ├── repository/               # PostgreSQL persistence (pgxpool)
│   └── service/                  # Link validation, pre-warmed creation & cached resolution
├── migrations/001_init.sql       # PostgreSQL schema (links + click_stats_hourly)
├── infra/
│   ├── terraform/                # Modular AWS IaC (vpc, s3 with Glacier lifecycle, compute with least-privilege IAM)
│   └── ansible/                  # K3s + Docker bootstrap playbook (bootstrap-k3s.yml)
├── k8s/                          # Deployments (maxUnavailable: 0), Services, HPA, Ingress, ConfigMap
├── monitoring/                   # Prometheus scrape config & Grafana dashboard JSON
├── loadtest/redirect_zipf.js     # k6 Zipf/Pareto 80/20 hot-link load test
├── Dockerfile.redirect-api       # Multi-stage distroless image (28.9 MB)
├── Dockerfile.analytics-worker   # Multi-stage distroless image (33.1 MB)
└── docker-compose.yml            # Local PostgreSQL 16 (port 5433), Redis 7 & MinIO
```

---

## Quick Start (Local)

1. **Start PostgreSQL, Redis, and MinIO:**
   ```bash
   docker compose up -d
   ```

2. **Run all TDD unit & validation tests:**
   ```bash
   go test -v ./...
   ```

3. **Run both microservices (in separate terminals):**
   ```bash
   go run ./cmd/redirect-api
   go run ./cmd/analytics-worker
   ```

4. **Test the full flow:**
   ```bash
   # Shorten a URL
   curl -X POST http://localhost:8080/api/v1/links \
     -H "Content-Type: application/json" \
     -d '{"long_url":"https://engineering.example.com/posts/go-concurrency","expires_in_hours":720}'

   # Test sub-10ms redirect (replace <short_code>)
   curl -i http://localhost:8080/<short_code>

   # Fetch aggregated click analytics
   curl http://localhost:8080/api/v1/links/<short_code>/analytics

   # Inspect Prometheus metrics
   curl http://localhost:8080/metrics
   ```

5. **Run benchmarks & load tests:**
   ```bash
   go run ./cmd/bench-cache
   go run ./cmd/e2e-analytics
   k6 run -e BASE_URL=http://localhost:8080 loadtest/redirect_zipf.js
   ```

---

## Cloud Deployment (AWS + Terraform + Ansible + K3s)

```bash
# 1. Provision AWS VPC, S3 Analytics Lake, IAM Role & EC2 t3.medium
cd infra/terraform
cp terraform.tfvars.example terraform.tfvars   # edit key_pair_name & s3_bucket_name
terraform init && terraform apply

# 2. Bootstrap Docker & K3s Kubernetes on the EC2 node
cd ../ansible
cp inventory.ini.example inventory.ini         # insert k3s_node_public_ip
ansible-playbook -i inventory.ini bootstrap-k3s.yml

# 3. Deploy Kubernetes manifests (or push to main to trigger GitHub Actions CI/CD)
kubectl apply -f k8s/

# 4. Tear down AWS resources when done to stop charges
cd ../terraform && terraform destroy
```
