.PHONY: help run dev build test test-coverage tidy migrate-up migrate-down swag docker-up docker-down

APP_NAME        := tavola
API_PKG         := ./cmd/api
WORKER_PKG      := ./cmd/worker
MIGRATIONS_DIR  := migrations
# Build the DSN from .env or environment for the migrate CLI target.
DB_URL          ?= postgres://$(DB_USER):$(DB_PASSWORD)@$(DB_HOST):$(DB_PORT)/$(DB_NAME)?sslmode=$(DB_SSLMODE)

help: ## Show this help
	@grep -E '^[a-zA-Z_-]+:.*?## .*$$' $(MAKEFILE_LIST) | sort | awk 'BEGIN {FS = ":.*?## "}; {printf "  \033[36m%-16s\033[0m %s\n", $$1, $$2}'

run: ## Run the API
	go run $(API_PKG)

worker: ## Run the background worker
	go run $(WORKER_PKG)

dev: ## Run the API with hot reload (requires air)
	air

build: ## Build API and worker binaries into ./bin
	go build -o bin/api$(shell go env GOEXE) $(API_PKG)
	go build -o bin/worker$(shell go env GOEXE) $(WORKER_PKG)

test: ## Run tests
	go test ./...

test-coverage: ## Run tests with coverage report
	go test -coverprofile=coverage.out ./...
	go tool cover -html=coverage.out -o coverage.html

tidy: ## Tidy go.mod/go.sum
	go mod tidy

migrate-up: ## Apply all up migrations (requires migrate CLI)
	migrate -path $(MIGRATIONS_DIR) -database "$(DB_URL)" up

migrate-down: ## Roll back one migration (requires migrate CLI)
	migrate -path $(MIGRATIONS_DIR) -database "$(DB_URL)" down 1

swag: ## Generate Swagger docs into ./internal/docs (requires swag)
	swag init -g cmd/api/main.go -o internal/docs --parseDependency --parseInternal

docker-up: ## Start local Postgres + Redis (if docker-compose.yml is added)
	docker compose up -d

docker-down: ## Stop local services
	docker compose down
