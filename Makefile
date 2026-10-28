SHELL := /bin/sh
.DEFAULT_GOAL := help

GOLANGCI_LINT ?= golangci-lint

.PHONY: help setup env run chat build test coverage lint format format-check check
help:
	@printf '%s\n' 'make setup    Download modules and create .env' 'make run      Start the chat' 'make build    Build bin/apartbot' 'make check    Run tests, golangci-lint and format checks' 'make coverage Show test coverage' 'make lint     Run golangci-lint'

setup: env
	go mod download

env:
	@if [ ! -e .env ]; then umask 077; cp .env.example .env; fi

run chat:
	@set -a; if [ -f .env ]; then . ./.env || exit $$?; fi; set +a; exec go run ./cmd/apartbot chat

build:
	go build -o bin/apartbot ./cmd/apartbot

test:
	go test -race ./...

coverage:
	go test -coverprofile=coverage.out ./...
	go tool cover -func=coverage.out

lint:
	$(GOLANGCI_LINT) run ./...

format:
	gofmt -w cmd internal

format-check:
	@test -z "$$(gofmt -l cmd internal)" || { gofmt -l cmd internal; exit 1; }

check: test lint format-check
