.PHONY: infra-up infra-down run-api run-worker build-api build-worker build-all test swagger migrate-up migrate-down

DATABASE_URL ?= postgres://blitzgate:blitzgate_secret@localhost:5432/blitzgate?sslmode=disable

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

swagger:
	swag init -g cmd/api/main.go -o docs --parseDependency --parseInternal

migrate-up:
	migrate -path migrations -database "$(DATABASE_URL)" up

migrate-down:
	migrate -path migrations -database "$(DATABASE_URL)" down 1
