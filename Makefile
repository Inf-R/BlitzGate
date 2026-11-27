.PHONY: infra-up infra-down run-api build-api test swagger migrate-up migrate-down

DATABASE_URL ?= postgres://blitzgate:blitzgate_secret@localhost:5432/blitzgate?sslmode=disable

infra-up:
	docker compose up -d postgres redis

infra-down:
	docker compose down

run-api:
	go run ./cmd/api

build-api:
	go build -o bin/api ./cmd/api

test:
	go test -v -race ./...

swagger:
	swag init -g cmd/api/main.go -o docs --parseDependency --parseInternal

migrate-up:
	migrate -path migrations -database "$(DATABASE_URL)" up

migrate-down:
	migrate -path migrations -database "$(DATABASE_URL)" down 1
