# Manual End-to-End Verification Report — BlitzGate API v1.0

- **Date:** November 30, 2026
- **Environment:** Local full-stack Docker Compose (`postgres:16-alpine`, `redis:7-alpine`, `blitzgate-api`, `blitzgate-worker`)
- **Interface:** Swagger UI (`http://localhost:8080/swagger/index.html`) + live external receiver (`webhook.site`)
- **Overall Result:** **PASSED** — all core flash-sale checkout, idempotency, rate-limiting, payment, and asynchronous HMAC webhook flows verified end-to-end.

---

## Step-by-Step Verification Summary

| Step | Endpoint | Expected Behavior | Observed Result | Status |
| :--- | :--- | :--- | :--- | :--- |
| 1 | `GET /health` | API, PostgreSQL, and Redis report healthy | `200 OK` (`database: "up"`, `redis: "up"`) | PASS |
| 2 | `POST /api/v1/auth/login` | Admin login issues Bearer JWT | `200 OK` (`admin@blitzgate.dev`), Bearer token authorized in Swagger UI | PASS |
| 3 | `POST /api/v1/events` | Admin creates published event & ticket tier | `201 Created` — *BlitzGate Concert 2026* (`VIP Flash`, IDR 500,000, stock `20`) | PASS |
| 4 | `POST /api/v1/webhooks` | Admin registers merchant URL & receives `whsec_...` secret | `201 Created` (`is_active: true`, `event_types: ["order.paid"]`) | PASS |
| 5 | `POST /api/v1/auth/register` | Buyer account created & JWT issued | `201 Created` (`pembeli1@example.com`, role `USER`) | PASS |
| 6a | `POST /api/v1/orders` (1st call) | Atomic stock deduction & `PENDING` order created | `201 Created` (`quantity: 1`, `total_price_idr: 500000`, `Idempotency-Key: demo-order-001`) | PASS |
| 6b | `POST /api/v1/orders` (Replay) | Same `Idempotency-Key` returns original order without double deduction | `200 OK`, identical `order.id`, headers `x-idempotency-replayed: true` & `x-ratelimit-remaining: 8` | PASS |
| 7 | `POST /api/v1/orders/{id}/pay` | Transitions order to `PAID` & enqueues async webhook job | `200 OK` (`status: "PAID"`), real-time POST (`344 bytes`) received by `webhook.site` | PASS |
| 8 | `GET /api/v1/webhooks/deliveries` | Admin inspects delivery audit log | `200 OK` — `status: "SUCCESS"`, `attempt_count: 1`, `max_attempts: 5`, `last_http_status: 200` | PASS |

---

## Verified Outbound Webhook Evidence (`order.paid`)

Delivered asynchronously by `blitzgate-worker` (`User-Agent: BlitzGate-Webhook/1.0`) to the registered merchant endpoint:

- **HTTP Method / Size:** `POST` (`344 bytes`)
- **Security & Tracing Headers:**
  - `x-webhook-event`: `order.paid`
  - `x-webhook-delivery-id`: `1e9fef2a-af76-4e2c-9e02-7506f09effcd`
  - `x-webhook-timestamp`: `1796049666`
  - `x-webhook-signature`: `sha256=b0949b9ab0e674710e93dcc8cdb446686434d9e4426aee636a714d00938743fc`
- **Associated Order:** `33719f18-5b97-4ff6-a572-d1f74a8db974` (`paid_at: 2026-11-30T14:41:05.473998Z`)

> Note: Dead Letter Queue (`DEAD_LETTER`) retry exhaustion & manual replay (`/api/v1/webhooks/deliveries/{id}/replay`) are verified separately in automated worker unit tests (`internal/worker/webhook_processor_test.go`) and live E2E test runs.

---

## Visual Evidence

### Swagger UI Endpoint Overview
![BlitzGate Swagger UI](screenshots/swagger-ui.png)

### Real-Time Outbound Webhook (`order.paid`) with HMAC-SHA256 Signature
![Live HMAC-SHA256 Webhook Delivery](screenshots/webhook-hmac.png)
