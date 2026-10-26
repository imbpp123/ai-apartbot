SHELL := /bin/sh
.DEFAULT_GOAL := help

PYTHON ?= python3
VENV ?= .venv
VENV_PYTHON = $(VENV)/bin/python

.PHONY: help setup install env run chat test lint format format-check coverage check

help:
	@printf '%s\n' \
	  'make setup         Create the virtual environment, install dependencies and create .env' \
	  'make env           Create .env without replacing an existing file' \
	  'make install       Install or update development dependencies' \
	  'make run           Start the chat (alias: make chat)' \
	  'make test          Run unit tests' \
	  'make lint          Check code with Ruff' \
	  'make format        Format code with Ruff' \
	  'make format-check  Check code formatting' \
	  'make coverage      Run tests and show coverage' \
	  'make check         Run tests, lint and formatting checks' \
	  'Options: PYTHON=python3.12 VENV=.venv'

setup: install env

$(VENV_PYTHON):
	$(PYTHON) -c 'import sys; sys.exit(0 if sys.version_info >= (3, 11) else "Python 3.11 or newer is required. Set PYTHON to its executable.")'
	$(PYTHON) -m venv "$(VENV)"

install: $(VENV_PYTHON)
	"$(VENV_PYTHON)" -m pip install -e '.[dev]'

env:
	@if [ ! -e .env ]; then umask 077; cp .env.example .env; fi

run chat:
	@set -a; if [ -f .env ]; then . ./.env || exit $$?; fi; set +a; \
	  exec "$(VENV_PYTHON)" -m apartbot chat

test:
	"$(VENV_PYTHON)" -m unittest discover -s tests -v

lint:
	"$(VENV_PYTHON)" -m ruff check src tests

format:
	"$(VENV_PYTHON)" -m ruff format src tests

format-check:
	"$(VENV_PYTHON)" -m ruff format --check src tests

coverage:
	"$(VENV_PYTHON)" -m coverage run -m unittest discover -s tests
	"$(VENV_PYTHON)" -m coverage report

check: test lint format-check
