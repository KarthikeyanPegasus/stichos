SHELL := /bin/bash
DATABASE_URL ?= postgres://localhost:5432/stitchos?sslmode=disable
TEST_DATABASE_URL ?= postgres://localhost:5432/stitchos_test?sslmode=disable

.PHONY: help db db-test api web test build fmt vet openapi-check ci

help:
	@echo "make db          create the local development database"
	@echo "make db-test     create the local integration-test database"
	@echo "make api         run the Go API on :8080 (migrations run on startup)"
	@echo "make web         run the Vite dev server on :5173"
	@echo "make test        run Go unit and integration tests"
	@echo "make build       build API binary and web assets"
	@echo "make fmt vet     format / vet Go code"

db:
	createdb stitchos 2>/dev/null || true

db-test:
	createdb stitchos_test 2>/dev/null || true

api:
	cd server && DATABASE_URL="$(DATABASE_URL)" go run ./cmd/api

web:
	cd web && npm run dev

test:
	cd server && TEST_DATABASE_URL="$(TEST_DATABASE_URL)" go test ./...

build:
	cd server && go build -o bin/api ./cmd/api
	cd web && npm run build

fmt:
	cd server && gofmt -w ./cmd ./internal

vet:
	cd server && go vet ./...

openapi-check:
	cd server && TEST_DATABASE_URL="$(TEST_DATABASE_URL)" go test ./internal/httpapi -run TestOpenAPIDrift

ci:
	cd server && test -z "$$(gofmt -l ./cmd ./internal)" && go vet ./... && 	  TEST_DATABASE_URL="$(TEST_DATABASE_URL)" go test -race -count=1 ./... && 	  TEST_DATABASE_URL="$(TEST_DATABASE_URL)" go test ./internal/httpapi -run TestOpenAPIDrift
	cd web && npm ci && npm run build
