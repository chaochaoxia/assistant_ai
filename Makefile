.PHONY: run test build tidy db-up db-down

GO_ENV := GO111MODULE=on

run:
	$(GO_ENV) go run ./cmd/server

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
