# Product Requirements Document (PRD): High-Throughput URL Shortener & Click Analytics Platform

> **Architecture Files in This Folder:**
> - Editable Excalidraw Diagram: [`architecture.excalidraw`](./architecture.excalidraw) *(open in VS Code Excalidraw extension or drag onto [excalidraw.com](https://excalidraw.com))*
> - Rendered Architecture Preview: [`architecture.png`](./architecture.png)

![High-Throughput URL Shortener & Click Analytics Architecture](./architecture.png)

---

## 1. What Are We Building? (In Plain English)

Everyone has used a short link like `bit.ly/3xK9pQ`. On the surface it looks simple, which makes many college students build a basic one-table CRUD version. **We are NOT building a basic CRUD app.**

In the real world, link platforms like Bitly solve **two completely different engineering problems at the same time**:
1. **Ultra-Fast Redirects (Speed Problem):** When 5,000 people click a viral link in the same second, the browser must be redirected to the real website in **under 10 milliseconds**. Hitting a traditional database on every click will slow down or crash.
2. **Click Analytics Pipeline (Data Engineering Problem):** Businesses want to see *how many people clicked, from which country, on mobile vs. desktop, and from which app (Twitter, WhatsApp, Email)*—**without slowing down the redirect by even 1 millisecond**.

**Our Solution:**  
We split the system into two decoupled paths in **Go**, backed by automated **AWS infrastructure (Terraform + Ansible + Kubernetes + GitHub Actions CI/CD)**:
- **The Fast Path (Hot Redirects):** Uses **Snowflake + Base62** IDs and **Redis Cache-Aside** so ~95% of clicks are answered directly from memory in **<8ms**.
- **The Data Pipeline Path (Async Click ETL):** Every redirect fires a non-blocking background event into **Redis Streams**. A separate **Go Analytics Worker Microservice** batches hundreds of click events together, updates live dashboard counters in **PostgreSQL**, and writes compressed raw event files into **AWS S3** (organized by date folders like a real data lake).
- **One-Command Cloud Setup:** **Terraform** builds the AWS network, S3 bucket, database, and server; **Ansible** installs Docker and lightweight Kubernetes (**K3s**); and **GitHub Actions** deploys code updates automatically with zero downtime.

---

## 2. Why This Project Helps Get You Shortlisted

- **Understood in 2 seconds by HR, respected by senior engineers:** Every recruiter knows what a URL shortener with click analytics does, while engineers love seeing cache-aside + streaming batch ETL + Terraform IaC.
- **Covers every Cloud, DevOps & Data keyword in the JD:** `GoLang`, `Microservices`, `Data Engineering`, `APIs`, `Terraform`, `AWS (VPC, EC2, S3, RDS, IAM)`, `Ansible`, `Kubernetes`, `Docker`, and `CI/CD`.
- **Budget-friendly AWS design:** Instead of leaving an expensive $73/month AWS EKS cluster running, Terraform spins up a single EC2 node running **K3s (real CNCF Kubernetes)** when you want to test on AWS—and `terraform destroy` tears it all down in 2 minutes so your total cloud bill stays **under $2**.

---

## 3. How the System Works End-to-End

### Flow A: Creating a Short Link (`POST /api/v1/links`)
1. A user sends a long URL (and optional expiry date or custom alias) to the **Link Management & Redirect Service (Go)**.
2. Instead of checking the database for random collisions, Go generates a unique 64-bit **Snowflake ID** in memory and converts it to a 7-character **Base62** string (`0-9`, `a-z`, `A-Z`, e.g., `7Kx9P2`).
3. The mapping is saved in **PostgreSQL** and pre-warmed in **Redis** so the very first viral burst of clicks is already cached.

### Flow B: The Sub-10ms Redirect (`GET /{short_code}`)
1. A visitor opens `https://sho.rt/7Kx9P2`.
2. Go checks **Redis** first (`GET link:7Kx9P2`):
   - **Cache Hit (~95% of traffic):** Gets the destination URL in `<1ms`.
   - **Cache Miss (~5% of traffic):** Reads from **PostgreSQL**, saves it in Redis with a 24-hour TTL (plus negative caching for invalid links so bots can't hammer Postgres), and returns the URL.
3. Before returning `HTTP 302 Found`, Go hands a tiny click struct (`code`, `timestamp`, `user_agent`, `referrer`, `hashed_ip`) to an in-memory buffered channel, which flushes asynchronously to **Redis Streams** (`clicks_stream`). **The visitor never waits for analytics.**

### Flow C: Click Analytics Data Pipeline (`Data Engineering`)
1. The **Analytics ETL Microservice (Go)** runs a consumer group reading `clicks_stream` in batches (every **500 events** or **5 seconds**, whichever comes first).
2. For each batch, it parses device type (`Mobile` / `Desktop`), browser, and country/region, then does two things in parallel:
   - **Fast Dashboard Aggregation:** Performs a single bulk `UPSERT` (`ON CONFLICT DO UPDATE`) into PostgreSQL `click_stats_hourly` so the analytics API responds instantly.
   - **Data Lake Archival:** Compresses the raw click events into `.jsonl.gz` files partitioned by date (`s3://<bucket>/clicks/dt=2026-12-16/batch_1734372000.jsonl.gz`) and uploads them to **AWS S3**.

### Flow D: Automated DevOps & Cloud Infrastructure (`Terraform + Ansible + CI/CD`)
1. **Terraform** creates the AWS VPC, subnets, Security Groups, IAM Roles, S3 Analytics Bucket, RDS PostgreSQL (or containerized Postgres for $0 testing), and EC2 instance.
2. **Ansible** connects via SSH and bootstraps Docker + **K3s Kubernetes** + Prometheus/Grafana in one command.
3. **GitHub Actions** runs on every `git push`: runs Go unit tests → lints code → scans the Docker image with **Trivy** → pushes the ~20 MB image → triggers a zero-downtime Kubernetes rolling update.

---

## 4. Tech Stack (And Why Each Piece Is There)

| Tool / Technology | Plain-English Role in This Project |
| :--- | :--- |
| **Go (Golang)** | Powers both microservices: handles thousands of redirects/sec and runs concurrent batch-ETL workers. |
| **Redis (Cache + Streams)** | Acts as a sub-millisecond read cache for hot links **and** a lightweight event stream buffering raw clicks. |
| **PostgreSQL** | Stores permanent short-link mappings and pre-aggregated hourly/daily click counters. |
| **AWS S3** | Cloud data lake storing compressed, date-partitioned raw click logs for long-term analytics. |
| **Terraform** | Infrastructure-as-Code tool that creates and destroys our entire AWS environment in <10 minutes. |
| **Ansible** | Configuration automation tool (~35 lines of YAML) that installs Docker and K3s Kubernetes on fresh AWS servers. |
| **Docker & Kubernetes (K3s)** | Packages services into tiny containers and runs them with auto-healing, rolling updates, and HPA autoscaling. |
| **GitHub Actions + Trivy** | Automated CI/CD pipeline that tests, security-scans, builds, and deploys every commit. |
| **Prometheus & Grafana** | Live dashboards showing Redirect RPS, p95 latency, Redis cache-hit %, and ETL events/minute. |

---

## 5. Concrete API, Database & S3 Data Layout

### Core REST Endpoints

1. **`POST /api/v1/links`** — Shorten a URL
   - **Request:**
     ```json
     {
       "long_url": "https://engineering.example.com/posts/go-concurrency",
       "expires_in_hours": 720
     }
     ```
   - **Response (`201 Created`):**
     ```json
     {
       "short_code": "7Kx9P2",
       "short_url": "https://sho.rt/7Kx9P2",
       "expires_at": "2027-01-15T18:00:00Z"
     }
     ```

2. **`GET /{short_code}`** — Redirect visitor (`302 Found` with `Location: <long_url>`, `<8ms` p95)

3. **`GET /api/v1/links/{short_code}/analytics?from=2026-12-01&to=2026-12-16`** — Fetch click metrics
   - **Response (`200 OK`):**
     ```json
     {
       "short_code": "7Kx9P2",
       "total_clicks": 14820,
       "by_device": {"mobile": 9640, "desktop": 5180},
       "top_referrers": {"linkedin.com": 6200, "direct": 4900, "x.com": 3720},
       "hourly_series": [
         {"hour": "2026-12-16T17:00:00Z", "clicks": 842}
       ]
     }
     ```

### Database Tables (PostgreSQL) & AWS S3 Layout

- **`links` table:** `id` (Snowflake bigint), `short_code` (unique index), `long_url`, `expires_at`, `is_active`, `created_at`
- **`click_stats_hourly` table:** `short_code`, `hour_bucket`, `device_type`, `country_code`, `referrer_domain`, `click_count` *(composite primary key for single-query `ON CONFLICT DO UPDATE` upserts)*
- **AWS S3 Partition Path:**
  ```text
  s3://url-shortener-analytics-lake/
    └── clicks/
         └── dt=2026-12-16/
              └── hour=18/
                   └── batch_01J9Z4K2.jsonl.gz
  ```

---

## 6. Phased Build Plan (Step-by-Step)

### Phase 1: Link Service, Snowflake Base62 Generator & Local Setup
**Goal:** Build the core link creation and Postgres lookup service cleanly in Go.
- Set up the repository (`/cmd/redirect-api`, `/cmd/analytics-worker`, `/internal/...`, `/infra/terraform`, `/infra/ansible`, `/k8s`).
- Write a `docker-compose.yml` with **PostgreSQL**, **Redis**, and **MinIO** (an S3-compatible local server so you can develop and test S3 uploads 100% offline for free before deploying to real AWS S3).
- Implement a collision-free **Snowflake 64-bit ID → Base62 encoder** in Go + unit tests.
- Build `POST /api/v1/links` and basic `GET /{short_code}` reading from Postgres.
- **Done When:** You can shorten a URL via `curl` and open `http://localhost:8080/7Kx9P2` in your browser to get redirected.

### Phase 2: Sub-10ms Redirects with Redis Cache-Aside & Abuse Protection
**Goal:** Make redirects blazingly fast and protect PostgreSQL from bot floods.
- Add **Redis Cache-Aside** on `GET /{short_code}` (check Redis → on miss query Postgres → populate Redis with 24h TTL).
- Add **Negative Caching** (cache `"NOT_FOUND"` for unknown codes for 5 minutes so repeated bad links don't hit Postgres) and IP rate limiting on link creation.
- Benchmark before vs. after caching to verify sub-10ms latency.
- **Done When:** `90%+` of repeat clicks never touch PostgreSQL and redirect p95 latency drops under `8ms`.

### Phase 3: Async Click Analytics Data Pipeline (Streaming + Batch ETL to Postgres & S3)
**Goal:** Add real Data Engineering without slowing down redirects.
- Add a non-blocking buffered channel in `redirect-api` that pushes click metadata to **Redis Streams** (`XADD clicks_stream * ...`).
- Build the **`analytics-worker` Go microservice** using Redis Consumer Groups (`XREADGROUP`):
  - Collect up to **500 events** (or flush every **5 seconds**).
  - Parse `User-Agent` (device/browser) and referrer domain.
  - Execute one bulk upsert into `click_stats_hourly` in PostgreSQL.
  - Gzip-compress the raw JSON lines and upload the partitioned batch file to S3 (MinIO locally, AWS S3 in cloud).
- Implement `GET /api/v1/links/{short_code}/analytics`.
- **Done When:** Firing 2,000 test clicks populates both the `/analytics` JSON dashboard endpoint and compressed `.jsonl.gz` files inside your S3 bucket within 5 seconds.

### Phase 4: Cloud Infrastructure Automation (Terraform + Ansible on AWS)
**Goal:** Automate real AWS + Kubernetes setup so you can spin it up in <10 minutes and tear it down anytime.
- Write modular **Terraform** (`/infra/terraform`):
  - `vpc` module (public/private subnets, security groups allowing HTTP/HTTPS + SSH)
  - `s3` module (analytics data lake bucket + lifecycle policy moving old logs to Glacier)
  - `compute` module (IAM instance profile with least-privilege S3 write access + EC2 `t3.medium` Ubuntu node)
- Write a clean **Ansible playbook** (`/infra/ansible/bootstrap-k3s.yml`) that installs Docker, K3s Kubernetes, and kubeconfig on the EC2 node.
- Test `terraform apply` → `ansible-playbook` → verify `kubectl get nodes` is `Ready`.
- **Done When:** One Terraform + Ansible run provisions a working Kubernetes cluster connected to AWS S3 in under 10 minutes.

### Phase 5: Kubernetes, GitHub Actions CI/CD, Observability & `k6` Benchmarks
**Goal:** Automate zero-downtime deployments and capture resume metrics.
- Build multi-stage `distroless` **Dockerfiles** (~20 MB) for `redirect-api` and `analytics-worker`.
- Write **Kubernetes manifests** (`/k8s`): Deployments (with rolling update strategy, readiness/liveness probes), Services, Ingress, and HPA.
- Create `.github/workflows/ci-cd.yml`: Go unit tests → `golangci-lint` → **Trivy** container security scan → Docker Hub / GHCR push → `kubectl rollout status`.
- Expose Prometheus metrics (`redirect_latency_seconds`, `redis_cache_hits_total`, `etl_events_processed_total`) and capture a Grafana screenshot + **`k6` load test report** for your GitHub `README.md`.
- Run `terraform destroy` once screenshots and benchmarks are saved so AWS costs stop immediately.

---

## 7. Resume Metrics Checklist (How You Measure Them)

| Metric on Your Resume | How You Measure It in Phase 5 | Expected Realistic Target |
| :--- | :--- | :--- |
| **Redirect Throughput & Latency** | Run `k6` with Zipf/pareto hot-link distribution (80% clicks on 20% links) | **3,500+ RPS** at **<8ms p95 redirect latency** |
| **Redis Cache-Hit Ratio** | Divide `redis_cache_hits_total / redirect_requests_total` in Prometheus | **93% – 96% cache-hit ratio** |
| **Analytics ETL Throughput** | Measure batch flush rate during `k6` traffic burst | **10,000+ click events/min** aggregated to Postgres & archived to AWS S3 with **0ms added redirect wait** |
| **Cloud Provisioning Speed** | Time `terraform apply` + `ansible-playbook` vs manual AWS Console setup | **From ~2 hours manual setup to <10 minutes** (100% reproducible) |
| **CI/CD & Zero-Downtime Rollout** | Trigger GitHub Actions deploy while `k6` is running continuously | **0% failed requests** during Kubernetes rolling update |
