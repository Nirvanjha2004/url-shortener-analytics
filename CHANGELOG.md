# Changelog & Engineering Fixes

All notable milestones, architectural additions, and bug/environment fixes are documented here.

## Phase 5 — Kubernetes, GitHub Actions CI/CD, Observability & Benchmarks
- Added Prometheus instrumentation (`internal/metrics/metrics.go`) exposing `redirect_latency_seconds`, `redirect_requests_total`, `redis_cache_hits_total`, `redis_cache_misses_total`, `etl_events_processed_total`, `etl_batches_flushed_total`, and `etl_flush_duration_seconds` on `/metrics` for both services.
- Added multi-stage non-root distroless Dockerfiles (`Dockerfile.redirect-api`: **28.9 MB**, `Dockerfile.analytics-worker`: **33.1 MB**).
- Added Kubernetes manifests (`k8s/`) with zero-downtime `RollingUpdate` (`maxUnavailable: 0`, `maxSurge: 1`), readiness/liveness probes, HPA (2–8 replicas), Service, Ingress, ConfigMap, and Secrets template.
- Added `.github/workflows/ci-cd.yml` (Go `-race` tests, `golangci-lint`, Terraform `fmt`/`validate`, Docker build, Trivy `CRITICAL,HIGH` scan, GHCR push, and `kubectl rollout status`).
- Added Prometheus scrape config (`monitoring/prometheus.yml`), Grafana dashboard (`monitoring/grafana-dashboard.json`), and `k6` Zipf/Pareto 80/20 load test (`loadtest/redirect_zipf.js`).
- **Fixes documented:**
  1. **Docker & CI Go version mismatch:** `go mod tidy` updated `go.mod` to `go 1.26.0` for latest `pgx`/`go-redis`/`prometheus` dependencies, causing `golang:1.24-alpine` builds to fail. Aligned `Dockerfile.redirect-api`, `Dockerfile.analytics-worker`, and `.github/workflows/ci-cd.yml` to Go `1.26`.
  2. **Docker build context bloat:** Added `.dockerignore` excluding `.git/`, `bin/`, `infra/`, `k8s/`, and diagrams, reducing build context from `88.55 MB` to `2.34 kB`.
  3. **CI/CD rollout command flag order:** Standardized `kubectl rollout status -n url-shortener deployment/...` to pass `k8s/k8s_test.go` validation.

## Phase 4 — Cloud Infrastructure Automation (Terraform + Ansible)
- Added modular AWS Terraform stack under `infra/terraform/` (`modules/vpc`, `modules/s3` with AES-256 encryption + Glacier lifecycle rule, `modules/compute` with IMDSv2 hop-limit 2 and least-privilege S3 write IAM instance profile on `t3.medium`).
- Added Ansible playbook `infra/ansible/bootstrap-k3s.yml` to install Docker, K3s Kubernetes, and configure kubeconfig on the EC2 node.
- Added TDD infrastructure validation suite (`infra/infra_test.go`) verifying module structure, least-privilege IAM, S3 security/lifecycle rules, and Ansible YAML validity.

## Phase 3 — Async Click Analytics Data Pipeline
- Added non-blocking buffered click event emitter (`internal/analytics/emitter.go`) flushing batches to Redis Streams (`clicks_stream`) with 0ms added redirect wait.
- Implemented `analytics-worker` (`cmd/analytics-worker/main.go`) reading via Redis Consumer Groups (`XREADGROUP`), aggregating up to 500 events / 5s into PostgreSQL `click_stats_hourly` (`unnest` bulk `ON CONFLICT DO UPDATE`), and archiving gzipped `.jsonl.gz` batches to date/hour-partitioned S3/MinIO paths (`clicks/dt=YYYY-MM-DD/hour=HH/batch_<id>.jsonl.gz`).
- Implemented `GET /api/v1/links/{short_code}/analytics?from=...&to=...` endpoint.
- Verified with TDD unit tests (`internal/analytics/*_test.go`, `internal/handler/link_handler_test.go`) and live 2,000-click E2E run (`cmd/e2e-analytics`): **3,692 RPS** redirects, 2,000/2,000 clicks aggregated, 4 `.jsonl.gz` files archived to MinIO in <1s.

## Phase 2 — Redis Cache-Aside, Negative Caching & IP Rate Limiting
- Added Redis Cache-Aside (`internal/cache/redis_cache.go`) with 24h TTL (clamped to `expires_at`), pre-warming on link creation, and 5m negative caching (`__NOT_FOUND__`) to protect PostgreSQL from bot scans.
- Added atomic Redis Lua fixed-window IP rate limiter (`internal/ratelimit/redis_limiter.go`) on `POST /api/v1/links`.
- Benchmarked (`cmd/bench-cache`): **1.247ms p95** cached redirect latency and **99.64% cache-hit ratio**.

## Phase 1 — Core Link Service, Snowflake Base62 & Local Stack
- Implemented 64-bit Snowflake ID + Base62 encoder (`internal/idgen`), PostgreSQL repository (`pgxpool`), link service, HTTP handlers, and `docker-compose.yml`.
- **Fixes documented:**
  1. **MinIO Docker image pull failure:** `minio/minio:latest` and `quay.io/minio/minio:latest` returned pull access denied / no manifest. Migrated `docker-compose.yml` to `cgr.dev/chainguard/minio:latest` and added automatic S3 bucket creation (`EnsureBucket`) in Go.
  2. **Host PostgreSQL port conflict (`5432`):** Defaulted Docker Compose host port and local `DATABASE_URL` to `5433` (still overrideable via `POSTGRES_PORT` / `DATABASE_URL`) so local PostgreSQL instances do not collide.
  3. **`.gitignore` overly broad binary ignore:** Anchored `/redirect-api` and `/analytics-worker` to repo root so `cmd/redirect-api/` and `cmd/analytics-worker/` source directories are tracked by Git.
