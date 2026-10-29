SHELL := /bin/sh
.DEFAULT_GOAL := help

GOLANGCI_LINT ?= golangci-lint
ARGS ?=

.PHONY: help setup env run chat telegram build test test-integration coverage lint format format-check check migrate-up migrate-down migrate-status
help:
	@printf '%s\n' 'make setup    Download modules and create .env' 'make run      Start the console chat' 'make telegram Start the Telegram bot' 'make build    Build bin/apartbot and bin/migrate' 'make check    Run tests, golangci-lint and format checks' 'make coverage Show test coverage' 'make lint     Run golangci-lint' 'make migrate-up      Apply pending migrations' 'make migrate-down    Roll back the last migration (deletes its data)' 'make migrate-status  Show migration status' 'make test-integration Run PostgreSQL tests using TEST_DATABASE_URL'

setup: env
	go mod download

env:
	@if [ ! -e .env ]; then umask 077; cp .env.example .env; fi

run chat:
	@set -a; if [ -f .env ]; then . ./.env || exit $$?; fi; set +a; exec go run ./cmd/apartbot chat $(ARGS)

telegram:
	@set -a; if [ -f .env ]; then . ./.env || exit $$?; fi; set +a; exec go run ./cmd/apartbot telegram

build:
	go build -o bin/apartbot ./cmd/apartbot
	go build -o bin/migrate ./cmd/migrate

migrate-up migrate-down migrate-status:
	@set -a; if [ -f .env ]; then . ./.env || exit $$?; fi; set +a; exec go run ./cmd/migrate $(patsubst migrate-%,%,$@)

test:
	go test -race ./...

test-integration:
	@test -n "$$TEST_DATABASE_URL" || { printf '%s\n' 'Set TEST_DATABASE_URL to a test PostgreSQL database.'; exit 1; }
	go test -race -count=1 ./migrations ./internal/repository ./internal/app

coverage:
	go test -coverprofile=coverage.out ./...
	go tool cover -func=coverage.out

lint:
	$(GOLANGCI_LINT) run ./...

format:
	gofmt -w cmd internal migrations

format-check:
	@test -z "$$(gofmt -l cmd internal migrations)" || { gofmt -l cmd internal migrations; exit 1; }

check: test lint format-check
