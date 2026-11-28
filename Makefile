.PHONY: up down infra-up infra-down docker-build run-api run-worker build-api build-worker build-all test test-integration load-test swagger migrate-up migrate-down

DATABASE_URL ?= postgres://blitzgate:blitzgate_secret@localhost:5432/blitzgate?sslmode=disable

# Full-stack Docker Compose (postgres + redis + auto-migrate + api + worker)
up:
	docker compose up -d --build

down:
	docker compose down

docker-build:
	docker build --target api -t blitzgate-api:latest .
	docker build --target worker -t blitzgate-worker:latest .

# Local infrastructure only (for running Go binaries natively)
infra-up:
	docker compose up -d postgres redis

infra-down:
	docker compose down

run-api:
	go run ./cmd/api

run-worker:
	go run ./cmd/worker

build-api:
	go build -o bin/api ./cmd/api

build-worker:
	go build -o bin/worker ./cmd/worker

build-all: build-api build-worker

test:
	go test -v ./...

test-integration:
	go test -v -tags=integration ./internal/integration/...

load-test:
	docker run --rm --add-host=host.docker.internal:host-gateway -e BASE_URL=http://host.docker.internal:8080 -i grafana/k6 run - < k6/flash_sale_load.js

swagger:
	swag init -g cmd/api/main.go -o docs --parseDependency --parseInternal

migrate-up:
	migrate -path migrations -database "$(DATABASE_URL)" up

migrate-down:
	migrate -path migrations -database "$(DATABASE_URL)" down 1
