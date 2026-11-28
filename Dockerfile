# syntax=docker/dockerfile:1

# ==========================================
# Stage 1: Build stripped static Go binaries
# ==========================================
FROM golang:1.27-alpine AS builder

WORKDIR /src

# Cache module downloads independently from source code changes
COPY go.mod go.sum ./
RUN go mod download

COPY . .

RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -tags="nomsgpack" -ldflags="-s -w" -o /out/api ./cmd/api && \
    CGO_ENABLED=0 GOOS=linux go build -trimpath -tags="nomsgpack" -ldflags="-s -w" -o /out/worker ./cmd/worker

# ==========================================
# Target 1: HTTP API (distroless non-root, zero shell)
# ==========================================
FROM gcr.io/distroless/static-debian12:nonroot AS api

WORKDIR /app
COPY --from=builder /out/api /app/api

USER nonroot:nonroot
EXPOSE 8080

HEALTHCHECK --interval=10s --timeout=3s --start-period=5s --retries=3 \
    CMD ["/app/api", "-healthcheck"]

ENTRYPOINT ["/app/api"]

# ==========================================
# Target 2: Async Webhook Worker (distroless non-root, zero shell)
# ==========================================
FROM gcr.io/distroless/static-debian12:nonroot AS worker

WORKDIR /app
COPY --from=builder /out/worker /app/worker

USER nonroot:nonroot

ENTRYPOINT ["/app/worker"]
