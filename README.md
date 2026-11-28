# BlitzGate

**High-Concurrency Flash-Sale Ticketing & Reliable Webhook Delivery Engine** built in Go.

BlitzGate is a production-oriented backend service engineered to handle high-concurrency flash-sale checkouts with **zero overselling**, strict **idempotency guarantees**, Redis-backed **sliding-window rate limiting & caching**, and **asynchronous outbound webhook delivery** with HMAC-SHA256 signing, exponential backoff retries, and Dead Letter Queue (DLQ) replay.

---

## Architecture Overview

```mermaid
flowchart LR
    Client["Client / k6 Load Test (500 VUs)"] --> API["Go API Container (Gin · Distroless)"]
    API <--> PG[("PostgreSQL 16\nACID Transactions & Atomic Stock")]
    API <--> Redis[("Redis 7\nLua Rate Limit, Event Cache & Asynq Queue")]
    Redis -->|Dequeue Jobs| Worker["Go Worker Container (Asynq · Distroless)"]
    Worker <--> PG
    Worker -->|"POST + X-Webhook-Signature (HMAC-SHA256)"| Merchant["Merchant Webhook Endpoint"]
    Worker -.->|"Max Attempts Exhausted"| DLQ["Dead Letter Queue (DLQ)"]
```

### Key Engineering Highlights
- **Zero Overselling:** Atomic conditional stock deduction (`UPDATE ticket_tiers SET available_stock = available_stock - $1 WHERE id = $2 AND available_stock >= $1`) backed by database `CHECK (available_stock >= 0)` constraints.
- **Idempotent Checkout:** Mandatory `Idempotency-Key` header with per-user unique constraints (`UNIQUE (user_id, idempotency_key)`) and transactional rollback protection against simultaneous duplicate requests.
- **Distributed Rate Limiting & O(1) Cache Invalidation:** Atomic Redis Lua sliding-window rate limiter (`429 Too Many Requests` with `X-RateLimit-*` and `Retry-After` headers) and versioned cache-aside for high-traffic event listing/details without blocking `KEYS` scans.
- **Reliable Async Webhook Worker:** Decoupled `cmd/worker` process consuming Asynq jobs from Redis, signing `<timestamp>.<raw_payload>` with HMAC-SHA256 (`X-Webhook-Signature`), retrying failures with exponential backoff, and moving exhausted jobs to `DEAD_LETTER` for manual replay.
- **Hardened Minimal Containers:** Multi-stage `Dockerfile` producing static stripped binaries on `gcr.io/distroless/static-debian12:nonroot` (zero shell, non-root `uid=65532`, self-contained `-healthcheck` probe).

---

## Load Testing & Benchmark Results (k6)

Tested against the full containerized stack (`docker compose up`) using [`k6/flash_sale_load.js`](k6/flash_sale_load.js) simulating a **500-VU flash-sale rush** competing for **200 tickets**:

| Metric | Target | Measured Result | Status |
| :--- | :--- | :--- | :--- |
| Peak Concurrent Virtual Users (VUs) | 500 VUs | **500 VUs** | PASS |
| Total HTTP Requests (25s run) | — | **49,584 reqs** (~1,916 req/s) | PASS |
| Overall Latency (`p95`) | `< 120ms` | **7.76ms** (`avg: 4.77ms`, `med: 1.39ms`) | PASS |
| Atomic Checkout Latency (`p95`) | `< 120ms` | **15.48ms** (`med: 3.65ms`) | PASS |
| Initial Stock vs Orders Created | Exact `200 / 200` | **200 created**, **10,101 `409 OUT_OF_STOCK`** | PASS |
| Overselling Rate | `0%` | **0%** (`remaining_stock = 0`) | PASS |
| Unexpected Error Rate (`5xx` / failed checks) | `< 1%` | **0.00%** (`49,520 / 49,520` checks passed) | PASS |

### Concurrency Integration Tests (`go test -tags=integration`)
- **Zero Overselling Stress Test:** 100 simultaneous goroutines competing for 25 tickets -> exactly `25` orders created, `75` `ErrOutOfStock`, `available_stock = 0`.
- **Duplicate Idempotency-Key Race Test:** 20 simultaneous goroutines sharing one `Idempotency-Key` -> exactly `1` order created, `19` replayed with identical `order.ID`, stock deducted exactly once.
- **Redis Lua Rate Limiter Concurrency Test:** 30 simultaneous goroutines against limit `10` -> exactly `10` allowed, `20` rejected.

---

## Project Structure

```text
blitzgate/
├── cmd/
│   ├── api/              # HTTP API entrypoint with graceful shutdown & -healthcheck probe
│   └── worker/           # Dedicated Asynq background worker entrypoint
├── internal/
│   ├── config/           # Environment configuration loader & validator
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
├── docker-compose.yml    # One-command full stack (postgres, redis, migrate, api, worker)
└── Makefile              # Developer workflow shortcuts
```

---

## Quick Start

### Option A: One-Command Full Stack (Docker Compose)
Runs PostgreSQL 16, Redis 7, automated SQL migrations, `blitzgate-api`, and `blitzgate-worker`:

```bash
docker compose up -d --build
```

- Health check (PostgreSQL + Redis): `GET http://localhost:8080/health`
- Swagger UI: `http://localhost:8080/swagger/index.html`

### Option B: Run Go Binaries Natively (Local Dev)
```bash
cp .env.example .env
make infra-up
make migrate-up

# Terminal 1 — HTTP API
make run-api

# Terminal 2 — Async Webhook Worker
make run-worker
```

### Running Tests & Load Benchmark
```bash
# Fast unit & HTTP handler tests
make test

# Concurrency integration tests (requires running Postgres & Redis)
make test-integration

# 500-VU k6 load test via Docker
make load-test
```

---

## Webhook Signature Verification

Every outbound webhook request sent by `cmd/worker` includes:
- `X-Webhook-Event`: event type (e.g., `order.paid`)
- `X-Webhook-Delivery-ID`: unique delivery UUID
- `X-Webhook-Timestamp`: Unix timestamp in seconds
- `X-Webhook-Signature`: `sha256=<hex_hmac>`

Merchants verify authenticity by computing `HMAC-SHA256(secret_key, "<X-Webhook-Timestamp>.<raw_request_body>")` and comparing against `X-Webhook-Signature` in constant time.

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
- [ ] **Cloud Deployment & CI/CD:** Linux VM provisioning, Caddy/Nginx HTTPS reverse proxy, and GitHub Actions CI/CD pipeline (lint -> test -> build/push image -> auto-deploy).
