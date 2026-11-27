# BlitzGate

**High-Concurrency Flash-Sale Ticketing & Reliable Webhook Delivery Engine** built in Go.

BlitzGate is a production-oriented backend service engineered to handle high-concurrency flash-sale checkouts with **zero overselling**, strict **idempotency guarantees**, and **asynchronous outbound webhook delivery** with HMAC-SHA256 signing, exponential backoff retries, and Dead Letter Queue (DLQ) replay.

---

## Architecture Overview

```mermaid
flowchart LR
    Client["Client / k6 Load Test"] --> API["Go API Service (Gin)"]
    API <--> PG[("PostgreSQL\nACID Transactions & Atomic Stock")]
    API <--> Redis[("Redis\nRate Limiting, Cache & Queue")]
    Redis --> Worker["Go Worker Service (Asynq)"]
    Worker <--> PG
    Worker -->|"POST + X-Webhook-Signature (HMAC-SHA256)"| Merchant["Merchant Webhook Endpoint"]
    Worker -.->|"Max Retries Exceeded"| DLQ["Dead Letter Queue"]
```

### Key Engineering Highlights
- **Zero Overselling:** Atomic conditional stock deduction (`UPDATE ticket_tiers SET available_stock = available_stock - $1 WHERE id = $2 AND available_stock >= $1`) backed by database `CHECK (available_stock >= 0)` constraints.
- **Idempotent Checkout:** Mandatory `Idempotency-Key` header with per-user unique constraints (`UNIQUE (user_id, idempotency_key)`) and transactional rollback protection against simultaneous duplicate requests.
- **Clean Architecture:** Strict separation across `handler` -> `service` -> `repository` -> `domain` with dependency injection and unit tests.
- **Observability & Security:** Structured JSON logging (`log/slog`), `X-Request-ID` propagation, bcrypt password hashing, JWT HS256 auth with role guards (`USER` / `ADMIN`), anti-IDOR ownership checks, and interactive OpenAPI/Swagger docs.

---

## Project Structure

```text
blitzgate/
├── cmd/api/              # HTTP API entrypoint with graceful shutdown
├── internal/
│   ├── config/           # Environment configuration loader & validator
│   ├── domain/           # Core entities, sentinel errors, interfaces
│   ├── handler/          # Gin HTTP handlers, routing, Swagger annotations
│   ├── middleware/       # Request ID, structured JSON logging, JWT & RBAC
│   ├── repository/
│   │   └── postgres/     # pgxpool SQL repositories
│   └── service/          # Business logic layer
├── pkg/
│   ├── crypto/           # Bcrypt & HMAC-SHA256 utilities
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

### 4. Start the API Server
```bash
make run-api
```

- Health check: `GET http://localhost:8080/health`
- Swagger UI: `http://localhost:8080/swagger/index.html`

---

## API Endpoints

| Method | Endpoint | Auth | Description |
| :--- | :--- | :--- | :--- |
| `GET` | `/health` | Public | API & PostgreSQL health check |
| `GET` | `/swagger/*any` | Public | Interactive Swagger/OpenAPI UI |
| `POST` | `/api/v1/auth/register` | Public | Register buyer account |
| `POST` | `/api/v1/auth/login` | Public | Authenticate and receive JWT |
| `GET` | `/api/v1/events` | Public | List published events & ticket stock |
| `GET` | `/api/v1/events/:id` | Public | Get event details with ticket tiers |
| `POST` | `/api/v1/events` | Admin | Create flash-sale event & ticket tiers |
| `POST` | `/api/v1/orders` | User | Atomic checkout (requires `Idempotency-Key` header) |
| `GET` | `/api/v1/orders` | User | List caller's orders |
| `GET` | `/api/v1/orders/:id` | User | Get order details (owner or admin only) |
| `POST` | `/api/v1/orders/:id/pay` | User | Confirm order payment (`PENDING` -> `PAID`) |

---

## Implementation Progress

- [x] **Core Ticketing API & Concurrency Control:** Clean architecture (`handler` -> `service` -> `repository`), JWT auth + RBAC, PostgreSQL schema & versioned migrations, atomic stock deduction, per-user idempotency keys, structured JSON logging, OpenAPI/Swagger docs, and unit/handler tests.
- [ ] **Redis Layer & Async Webhook Worker:** Sliding-window rate limiter, event caching, webhook endpoint management API, dedicated Asynq worker (`cmd/worker`), HMAC-SHA256 payload signing, exponential backoff retries, and Dead Letter Queue (DLQ) inspection/replay.
- [ ] **Containerization & Load Testing:** Multi-stage Dockerfiles (`< 25MB` runtime images), full-stack `docker-compose.yml`, integration tests, and k6 flash-sale load test suite (target: 500 VUs, 0% overselling, p95 < 120ms).
- [ ] **Cloud Deployment & CI/CD:** Linux VM provisioning, Caddy/Nginx HTTPS reverse proxy, GitHub Actions CI/CD pipeline, and published k6 benchmark metrics.
