SHELL := /bin/sh
.DEFAULT_GOAL := help

GOLANGCI_LINT ?= golangci-lint
VERSION ?= dev
COMMIT ?= $(shell git rev-parse HEAD 2>/dev/null || printf unknown)
LDFLAGS := -X main.version=$(VERSION) -X main.commit=$(COMMIT)
GO_VERSION := $(shell awk '$$1 == "go" { print $$2 }' go.mod)
IMAGE ?= wohnzilla:dev
PLATFORM ?= linux/amd64

.PHONY: help setup env run telegram build image test test-integration coverage lint format format-check check migrate-up migrate-down migrate-status postalcodes
help:
	@printf '%s\n' 'make setup    Download modules and create .env' 'make run      Start Apartbot with both Telegram clients' 'make telegram Alias for make run' 'make build    Build bin/apartbot and bin/migrate' 'make image    Build the Docker image' 'make check    Run tests, golangci-lint and format checks' 'make test     Run all tests with the race detector' 'make format   Format the Go code' 'make coverage Show test coverage' 'make lint     Run golangci-lint' 'make migrate-up      Apply pending migrations' 'make migrate-down    Roll back the last migration (deletes its data)' 'make migrate-status  Show migration status' 'make test-integration Run PostgreSQL tests using TEST_DATABASE_URL' 'make postalcodes Rebuild the postal code to Ortsteil table'

setup: env
	go mod download

env:
	@if [ ! -e .env ]; then umask 077; cp .env.example .env; fi

run telegram:
	@set -a; if [ -f .env ]; then . ./.env || exit $$?; fi; set +a; exec go run ./cmd/apartbot

build:
	go build -trimpath -ldflags "$(LDFLAGS)" -o bin/apartbot ./cmd/apartbot
	go build -trimpath -ldflags "$(LDFLAGS)" -o bin/migrate ./cmd/migrate

image:
	docker build --platform "$(PLATFORM)" --build-arg GO_VERSION="$(GO_VERSION)" --build-arg VERSION="$(VERSION)" --build-arg COMMIT="$(COMMIT)" -t "$(IMAGE)" .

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
	gofmt -w cmd internal migrations tools

format-check:
	@test -z "$$(gofmt -l cmd internal migrations tools)" || { gofmt -l cmd internal migrations tools; exit 1; }

check: test lint format-check

postalcodes:
	go run ./tools/postalcodes -download .cache/postalcodes
	go run ./tools/postalcodes .cache/postalcodes/*.json
