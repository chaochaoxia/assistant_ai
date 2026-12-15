.PHONY: run test build tidy db-up db-down redis-up redis-down ingest mcp-run web-dev web-build

GO_ENV := GO111MODULE=on

run:
	$(GO_ENV) go run ./cmd/server

mcp-run:
	$(GO_ENV) go run ./cmd/mcp-arammayhem

ingest:
	$(GO_ENV) go run ./cmd/ingest -file knowledge/lol_aram_hextech_4_0.md -visibility public -query "装甲冲击 秘术冲拳 怎么选"

test:
	$(GO_ENV) go test -v ./...

build:
	$(GO_ENV) go build -o bin/server ./cmd/server

tidy:
	$(GO_ENV) go mod tidy

db-up:
	docker compose up -d postgres

db-down:
	docker compose down

redis-up:
	docker compose up -d redis

redis-down:
	docker compose stop redis

web-dev:
	cd web && npm run dev

web-build:
	cd web && npm run build
