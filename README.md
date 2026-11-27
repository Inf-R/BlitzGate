# BlitzGate

**High-Concurrency Flash-Sale Ticketing & Reliable Webhook Delivery Engine** built in Go.

BlitzGate is a production-oriented backend service engineered to handle high-concurrency flash-sale checkouts with **zero overselling**, strict **idempotency guarantees**, Redis-backed **sliding-window rate limiting & caching**, and **asynchronous outbound webhook delivery** with HMAC-SHA256 signing, exponential backoff retries, and Dead Letter Queue (DLQ) replay.

---

## Architecture Overview

```mermaid
flowchart LR
    Client["Client / k6 Load Test"] --> API["Go API Service (Gin)"]
    API <--> PG[("PostgreSQL\nACID Transactions & Atomic Stock")]
    API <--> Redis[("Redis\nLua Rate Limit, Event Cache & Asynq Queue")]
    Redis -->|Dequeue Jobs| Worker["Go Worker Service (Asynq)"]
    Worker <--> PG
    Worker -->|"POST + X-Webhook-Signature (HMAC-SHA256)"| Merchant["Merchant Webhook Endpoint"]
    Worker -.->|"Max Attempts Exhausted"| DLQ["Dead Letter Queue (DLQ)"]
```

### Key Engineering Highlights
- **Zero Overselling:** Atomic conditional stock deduction (`UPDATE ticket_tiers SET available_stock = available_stock - $1 WHERE id = $2 AND available_stock >= $1`) backed by database `CHECK (available_stock >= 0)` constraints.
- **Idempotent Checkout:** Mandatory `Idempotency-Key` header with per-user unique constraints (`UNIQUE (user_id, idempotency_key)`) and transactional rollback protection against simultaneous duplicate requests.
- **Distributed Rate Limiting & O(1) Cache Invalidation:** Atomic Redis Lua sliding-window rate limiter (`429 Too Many Requests` with `X-RateLimit-*` and `Retry-After` headers) and versioned cache-aside for high-traffic event listing/details without blocking `KEYS` scans.
- **Reliable Async Webhook Worker:** Decoupled `cmd/worker` process consuming Asynq jobs from Redis, signing `<timestamp>.<raw_payload>` with HMAC-SHA256 (`X-Webhook-Signature`), retrying failures with exponential backoff, and moving exhausted jobs to `DEAD_LETTER` for manual replay.
- **Clean Architecture & Security:** Strict `handler` -> `service` -> `repository` -> `domain` separation, structured JSON logging (`log/slog`), `X-Request-ID` propagation, bcrypt + JWT HS256 RBAC (`USER` / `ADMIN`), anti-IDOR ownership checks, secret masking, and interactive Swagger/OpenAPI docs.

---

## Project Structure

```text
blitzgate/
├── cmd/
│   ├── api/              # HTTP API entrypoint with graceful shutdown
│   └── worker/           # Dedicated Asynq background worker entrypoint
├── internal/
│   ├── config/           # Environment configuration loader & validator
│   ├── domain/           # Core entities, sentinel errors, interfaces
│   ├── handler/          # Gin HTTP handlers, routing, Swagger annotations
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
├── docker-compose.yml    # Local PostgreSQL 16 + Redis 7 stack
└── Makefile              # Developer workflow shortcuts
```

---

## Quick Start (Local Development)

### Prerequisites
- Go 1.22+
- Docker Desktop (for PostgreSQL 16 & Redis 7)
- `migrate` CLI & `swag` CLI

### 1. Configure Environment
```bash
cp .env.example .env
```

### 2. Start PostgreSQL & Redis
```bash
make infra-up
```

### 3. Run Database Migrations
```bash
make migrate-up
```

### 4. Start the API & Worker Services (in two terminals)
```bash
# Terminal 1 — HTTP API
make run-api

# Terminal 2 — Async Webhook Worker
make run-worker
```

- Health check (PostgreSQL + Redis): `GET http://localhost:8080/health`
- Swagger UI: `http://localhost:8080/swagger/index.html`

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
- [ ] **Containerization & Load Testing:** Multi-stage Dockerfiles (`< 25MB` runtime images), full-stack `docker-compose.yml`, integration tests, and k6 flash-sale load test suite (target: 500 VUs, 0% overselling, p95 < 120ms).
- [ ] **Cloud Deployment & CI/CD:** Linux VM provisioning, Caddy/Nginx HTTPS reverse proxy, GitHub Actions CI/CD pipeline, and published k6 benchmark metrics.
