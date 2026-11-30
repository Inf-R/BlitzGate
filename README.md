  # BlitzGate

[![CI/CD Pipeline](https://github.com/Inf-R/blitzgate/actions/workflows/ci-cd.yml/badge.svg)](https://github.com/Inf-R/blitzgate/actions/workflows/ci-cd.yml)
![Go](https://img.shields.io/badge/Go-1.27-00ADD8?logo=go&logoColor=white)
![PostgreSQL](https://img.shields.io/badge/PostgreSQL-16-4169E1?logo=postgresql&logoColor=white)
![Redis](https://img.shields.io/badge/Redis-7-DC382D?logo=redis&logoColor=white)
![Docker](https://img.shields.io/badge/Docker-Distroless%20Non--Root-2496ED?logo=docker&logoColor=white)

**High-Concurrency Flash-Sale Ticketing & Reliable Webhook Delivery Engine** built from scratch in Go.

BlitzGate is a production-grade backend & cloud engineering project built to handle bursty flash-sale checkouts with **0% overselling**, strict **idempotency guarantees**, **Redis Lua sliding-window rate limiting & O(1) versioned caching**, and **decoupled asynchronous webhook delivery** featuring HMAC-SHA256 anti-replay signing, exponential backoff retries, Dead Letter Queue (DLQ) replay, hardened distroless containers, automatic HTTPS reverse proxying, and a 4-stage GitHub Actions CI/CD pipeline.

---

## Architecture Overview

```mermaid
flowchart LR
    Client["Client / k6 Load Test (500 VUs)"] -->|HTTPS 443| Caddy["Caddy Reverse Proxy\nAuto-TLS · Security Headers"]
    Caddy -->|Internal Network| API["Go API Container\nGin · Distroless Non-Root"]

    subgraph Internal["Isolated Docker Network (No Public DB/Redis Ports)"]
        PG[("PostgreSQL 16\nACID · Atomic Stock · Audit Trail")]
        Redis[("Redis 7\nLua Rate Limit · Cache · Asynq Queue")]
        Worker["Go Worker Container\nAsynq · Distroless Non-Root"]
    end

    API <--> PG
    API <--> Redis
    Redis -->|Dequeue Jobs| Worker
    Worker <--> PG
    Worker -->|"POST + X-Webhook-Signature (HMAC-SHA256)"| Merchant["Merchant Webhook Endpoint"]
    Worker -.->|"Max Attempts Exhausted"| DLQ["Dead Letter Queue (DLQ)"]
```

### Key Engineering Highlights
- **Zero Overselling:** Atomic conditional stock deduction (`UPDATE ticket_tiers SET available_stock = available_stock - $1 WHERE id = $2 AND available_stock >= $1`) backed by database `CHECK (available_stock >= 0)` constraints.
- **Race-Safe Idempotent Checkout:** Mandatory `Idempotency-Key` header enforced by `UNIQUE (user_id, idempotency_key)` plus `ON CONFLICT DO NOTHING` transactional rollback protection against simultaneous duplicate requests (`X-Idempotency-Replayed: true`).
- **Distributed Rate Limiting & O(1) Cache Invalidation:** Atomic Redis Lua sliding-window rate limiter (`429 Too Many Requests` with `X-RateLimit-*` and `Retry-After` headers, fail-open resilience) and versioned cache-aside (`INCR` version counter instead of blocking `KEYS` scans).
- **Reliable Async Webhook Worker:** Separate `cmd/worker` container consuming Asynq jobs from Redis, signing `<timestamp>.<raw_payload>` with HMAC-SHA256 (`X-Webhook-Signature`), retrying failures with exponential backoff, and moving exhausted jobs to `DEAD_LETTER` for manual replay.
- **Hardened Distroless Containers:** Single multi-stage `Dockerfile` producing stripped static binaries (`-trimpath -tags="nomsgpack" -ldflags="-s -w"`) on `gcr.io/distroless/static-debian12:nonroot` (zero shell, non-root `uid=65532`, built-in `-healthcheck` binary probe).
- **Cloud-Ready Operations & CI/CD:** Caddy reverse proxy with automatic Let's Encrypt HTTPS & security headers, UFW + fail2ban VM hardening script, and a 4-stage GitHub Actions pipeline pushing images to GHCR with optional zero-touch SSH auto-deploy.

---

## Load Testing & Benchmark Results (k6)

Benchmarked against the containerized full stack (`docker compose up`) using [`k6/flash_sale_load.js`](k6/flash_sale_load.js) simulating a **500-VU flash-sale rush** competing for **200 tickets**:

| Metric | Target | Measured Result | Status |
| :--- | :--- | :--- | :--- |
| Peak Concurrent Virtual Users (VUs) | 500 VUs | **500 VUs** | PASS |
| Total HTTP Requests (25s run) | — | **50,021 reqs** (~1,939 req/s) | PASS |
| Overall Latency (`p95`) | `< 120ms` | **7.94ms** (`avg: 2.96ms`, `med: 1.48ms`) | PASS |
| Atomic Checkout Write Latency (`p95`) | `< 120ms` | **13.28ms** (`avg: 7.09ms`, `med: 3.94ms`) | PASS |
| Initial Stock vs Orders Created | Exact `200 / 200` | **200 created**, **10,195 `409 OUT_OF_STOCK`** | PASS |
| Overselling Rate | `0%` | **0%** (`remaining_stock = 0`) | PASS |
| Unexpected Error Rate (`5xx` / failed checks) | `< 1%` | **0.00%** (`49,957 / 49,957` checks passed) | PASS |

### Concurrency Integration Tests (`go test -race -tags=integration`)
- **Zero Overselling Stress Test:** 100 simultaneous goroutines released via a start barrier competing for 25 tickets -> exactly `25` orders created, `75` `ErrOutOfStock`, `available_stock = 0`.
- **Duplicate Idempotency-Key Race Test:** 20 simultaneous goroutines sharing one `Idempotency-Key` -> exactly `1` order created, `19` replayed with identical `order.ID`, stock deducted once.
- **Redis Lua Rate Limiter Concurrency Test:** 30 simultaneous goroutines against limit `10` -> exactly `10` allowed, `20` rejected.

### Manual End-to-End Verification
Full Swagger UI + live external `webhook.site` HMAC-SHA256 verification log: [docs/MANUAL_E2E_VERIFICATION.md](docs/MANUAL_E2E_VERIFICATION.md).

---

## Verification Screenshots

<details open>
<summary><strong>Swagger UI, Live HMAC Webhook Delivery, Concurrency Tests, k6 500-VU Benchmark & CI/CD Pipeline</strong></summary>

### 1. Interactive Swagger / OpenAPI UI
![BlitzGate Swagger UI](docs/screenshots/swagger-ui.png)

### 2. Live Outbound Webhook with HMAC-SHA256 Anti-Replay Headers (`webhook.site`)
![Live HMAC-SHA256 Webhook Delivery](docs/screenshots/webhook-hmac.png)

### 3. Concurrency Integration Tests (`-tags=integration`) & Docker Stack Health
![Concurrency Integration Tests & Docker Health](docs/screenshots/integration-tests.jpg)

### 4. k6 500-VU Flash-Sale Load Test Thresholds & Zero-Overselling Verification
![k6 500-VU Load Test Thresholds](docs/screenshots/k6-benchmark.png)

### 5. GitHub Actions 4-Stage CI/CD Pipeline (Passing on `main`)
![GitHub Actions CI/CD Pipeline](docs/screenshots/github-actions-ci.png)

</details>

---

## Project Structure

```text
blitzgate/
├── .github/workflows/
│   └── ci-cd.yml         # 4-stage CI/CD: lint/test -> integration -> GHCR push -> SSH deploy
├── cmd/
│   ├── api/              # HTTP API entrypoint with graceful shutdown & -healthcheck probe
│   └── worker/           # Dedicated Asynq background worker entrypoint
├── deploy/
│   ├── Caddyfile         # Auto-HTTPS reverse proxy with HSTS & security headers
│   ├── docker-compose.prod.yml  # Isolated production stack (ports 80/443 public only)
│   ├── .env.prod.example # Production secrets template
│   └── setup-vm.sh       # Ubuntu 22.04/24.04 Docker + UFW + fail2ban hardening script
├── internal/
│   ├── config/           # Environment configuration loader & fail-fast validator
│   ├── domain/           # Core entities, sentinel errors, interfaces
│   ├── handler/          # Gin HTTP handlers, routing, Swagger annotations
│   ├── integration/      # Concurrency integration tests against live Postgres & Redis
│   ├── middleware/       # Request ID, JSON logger, JWT & RBAC, Redis rate limiter
│   ├── repository/
│   │   ├── postgres/     # pgxpool SQL repositories
│   │   └── redis/        # Sliding-window Lua rate limiter, versioned cache, Asynq producer
│   ├── service/          # Business logic layer
│   └── worker/           # Webhook delivery processor (HMAC signing, backoff, DLQ)
├── pkg/
│   ├── crypto/           # Bcrypt & constant-time HMAC-SHA256 utilities
│   ├── jwt/              # JWT generation & verification
│   └── response/         # Uniform JSON API envelope & error mapping
├── migrations/           # Versioned PostgreSQL migrations (golang-migrate)
├── docs/                 # Auto-generated OpenAPI / Swagger specification
├── k6/                   # 500-VU flash-sale load test script
├── Dockerfile            # Multi-stage distroless build (targets: api & worker)
├── docker-compose.yml    # One-command local full stack (postgres, redis, migrate, api, worker)
└── Makefile              # Developer workflow shortcuts
```

---

## Quick Start (Local)

### Option A: One-Command Full Stack (Docker Compose)
Starts PostgreSQL 16, Redis 7, automated SQL migrations, `blitzgate-api`, and `blitzgate-worker`:

```bash
docker compose up -d --build
```

- Health check (PostgreSQL + Redis): `GET http://localhost:8080/health`
- Swagger UI: `http://localhost:8080/swagger/index.html`

### Option B: Run Go Binaries Natively
```bash
cp .env.example .env
make infra-up
make migrate-up

# Terminal 1 — HTTP API
make run-api

# Terminal 2 — Async Webhook Worker
make run-worker
```

### Tests & Load Benchmark
```bash
# Fast unit & HTTP handler tests
make test

# Concurrency integration tests (requires running Postgres & Redis)
make test-integration

# 500-VU k6 load test via Docker
make load-test
```

---

## CI/CD Pipeline & Cloud Production Deployment

### GitHub Actions Pipeline (`.github/workflows/ci-cd.yml`)
1. **Lint & Unit Tests:** `gofmt` verification, `go vet` (including integration build tag), `go test -race -coverprofile`, and `docker-compose.prod.yml` syntax validation.
2. **Concurrency Integration Tests:** Spins up live PostgreSQL 16 and Redis 7 service containers, applies SQL migrations, and executes all race-condition tests with `-race`.
3. **Build & Push Images:** Multi-stage Buildx build with GitHub Actions layer cache; pushes `ghcr.io/<owner>/blitzgate-api` and `blitzgate-worker` (`latest` + `sha-<short>`) on merges to `main`.
4. **Automated SSH Deployment (Opt-In):** Enabled when repository variable `DEPLOY_ENABLED=true` and secrets `SSH_HOST`, `SSH_USER`, `SSH_PRIVATE_KEY` (optional: `SSH_PORT`) are configured. Syncs `deploy/` & `migrations/`, pulls new SHA-tagged images, runs migrations, restarts containers, and verifies `/app/api -healthcheck`.

### Provisioning a Cloud Linux VM (AWS EC2 / GCP / VPS)
```bash
# 1. On a fresh Ubuntu 22.04/24.04 VM: install Docker, UFW (22/80/443 only), and fail2ban
sudo bash deploy/setup-vm.sh

# 2. Configure production secrets on the VM
cp deploy/.env.prod.example /opt/blitzgate/deploy/.env.prod
# Edit /opt/blitzgate/deploy/.env.prod (set DOMAIN, POSTGRES_PASSWORD, REDIS_PASSWORD, JWT_SECRET)

# 3. Launch isolated production stack with automatic Let's Encrypt HTTPS
cd /opt/blitzgate
docker compose -f deploy/docker-compose.prod.yml --env-file deploy/.env.prod up -d

# 4. Verify HTTPS & security headers
curl -i https://<your-domain>/health
```

---

## Webhook Signature Verification

Every outbound webhook request sent by `cmd/worker` includes:
- `X-Webhook-Event`: event type (e.g., `order.paid`)
- `X-Webhook-Delivery-ID`: unique delivery UUID
- `X-Webhook-Timestamp`: Unix timestamp in seconds
- `X-Webhook-Signature`: `sha256=<hex_hmac>`

Merchants verify authenticity by computing `HMAC-SHA256(secret_key, "<X-Webhook-Timestamp>.<raw_request_body>")` and comparing against `X-Webhook-Signature` in constant time, rejecting stale timestamps (e.g., older than 5 minutes) to prevent replay attacks.

---

## API Endpoints

| Method | Endpoint | Auth | Description |
| :--- | :--- | :--- | :--- |
| `GET` | `/health` | Public | API, PostgreSQL & Redis health check |
| `GET` | `/swagger/*any` | Public | Interactive Swagger/OpenAPI UI |
| `POST` | `/api/v1/auth/register` | Public | Register buyer account (IP rate-limited) |
| `POST` | `/api/v1/auth/login` | Public | Authenticate and receive JWT (IP rate-limited) |
| `GET` | `/api/v1/events` | Public | List published events & ticket stock (Redis cached) |
| `GET` | `/api/v1/events/:id` | Public | Get event details with ticket tiers (Redis cached) |
| `POST` | `/api/v1/events` | Admin | Create flash-sale event & ticket tiers |
| `POST` | `/api/v1/orders` | User | Atomic checkout (`Idempotency-Key` + user rate limit) |
| `GET` | `/api/v1/orders` | User | List caller's orders |
| `GET` | `/api/v1/orders/:id` | User | Get order details (owner or admin only) |
| `POST` | `/api/v1/orders/:id/pay` | User | Confirm payment (`PENDING` -> `PAID`) & dispatch webhook |
| `POST` | `/api/v1/webhooks` | Admin | Register merchant webhook endpoint & generate signing secret |
| `GET` | `/api/v1/webhooks` | Admin | List registered webhook endpoints (masked secrets) |
| `GET` | `/api/v1/webhooks/deliveries` | Admin | Inspect delivery audit logs (`?status=DEAD_LETTER`) |
| `POST` | `/api/v1/webhooks/deliveries/:id/replay` | Admin | Replay a `DEAD_LETTER` delivery back into the worker queue |

---

## Implementation Progress

- [x] **Core Ticketing API & Concurrency Control:** Clean architecture (`handler` -> `service` -> `repository`), JWT auth + RBAC, PostgreSQL schema & versioned migrations, atomic stock deduction, per-user idempotency keys, structured JSON logging, OpenAPI/Swagger docs, and unit/handler tests.
- [x] **Redis Layer & Async Webhook Worker:** Atomic Lua sliding-window rate limiter, versioned event cache-aside, extended PostgreSQL + Redis `/health`, webhook endpoint & delivery API, dedicated Asynq worker (`cmd/worker`), HMAC-SHA256 signing, exponential backoff retries, and Dead Letter Queue (DLQ) inspection/replay.
- [x] **Containerization, Concurrency Integration Tests & Load Testing:** Multi-stage distroless non-root Dockerfiles (`api` & `worker`), one-command full-stack `docker-compose.yml` with auto-migrations, live PostgreSQL/Redis concurrency integration tests, and verified 500-VU k6 flash-sale benchmark (`p95 = 7.76ms`, `0% overselling`).
- [x] **Cloud Deployment & CI/CD:** Isolated production stack with Caddy automatic HTTPS reverse proxy & security headers, Ubuntu VM firewall/fail2ban provisioning script, and 4-stage GitHub Actions CI/CD pipeline with GHCR publishing & opt-in SSH auto-deploy.
