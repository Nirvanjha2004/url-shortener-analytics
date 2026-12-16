# High-Throughput URL Shortener & Click Analytics Platform

A Go microservices URL shortener and async click analytics platform backed by PostgreSQL, Redis, S3/MinIO, Terraform, Ansible, and Kubernetes (K3s).

See [`PRD.md`](./PRD.md) and [`architecture.png`](./architecture.png) for the full architecture and phased roadmap.

## Project Structure

```text
.
├── cmd/
│   ├── redirect-api/       # Link creation & sub-10ms redirect HTTP service
│   └── analytics-worker/   # Async click ETL consumer (Phase 3)
├── internal/
│   ├── config/             # Environment configuration
│   ├── handler/            # HTTP handlers & routing
│   ├── idgen/              # Collision-free 64-bit Snowflake ID & Base62 encoder
│   ├── model/              # Domain & API structs
│   ├── repository/         # PostgreSQL persistence (pgxpool)
│   └── service/            # Link validation, creation & resolution logic
├── migrations/             # PostgreSQL DDL scripts
├── infra/
│   ├── terraform/          # AWS IaC modules (Phase 4)
│   └── ansible/            # K3s bootstrap playbook (Phase 4)
├── k8s/                    # Kubernetes manifests (Phase 5)
└── docker-compose.yml      # Local PostgreSQL, Redis & MinIO stack
```

## Quick Start (Phase 1)

1. **Start local dependencies (PostgreSQL, Redis, MinIO):**
   ```bash
   docker compose up -d
   ```

2. **Run unit tests:**
   ```bash
   go test -v ./...
   ```

3. **Run the Link & Redirect API:**
   ```bash
   go run ./cmd/redirect-api
   ```

4. **Shorten a URL & test redirect:**
   ```bash
   curl -X POST http://localhost:8080/api/v1/links \
     -H "Content-Type: application/json" \
     -d '{"long_url":"https://engineering.example.com/posts/go-concurrency","expires_in_hours":720}'

   # Replace <short_code> with the returned code:
   curl -i http://localhost:8080/<short_code>
   ```
