# Wohnzilla CI Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Check pull requests and main pushes in GitHub without production credentials or deployment.

**Architecture:** Use GitHub-hosted Ubuntu runners and existing Make targets. Run unit checks and builds in one job, and PostgreSQL tests in a separate job with a temporary PostgreSQL service.

**Tech Stack:** Go from go.mod, Make, PostgreSQL 18, golangci-lint, GitHub Actions.

**Spec:** Stage 2 of the release plan approved in this chat. Current local settings belong to production, including the acceptance channel. Production starts with an empty database; the local database is not copied. This task changes CI only.

## Global Constraints

- Run on pull requests to main and pushes to main.
- Use GitHub-hosted runners only. Do not deploy or read production secrets.
- Take the Go version from go.mod. Keep module dependencies unchanged.
- Check formatting, race tests, go vet, lint and both binaries.
- Run PostgreSQL integration tests, including migrations from an empty schema.
- Pin actions to full commit SHAs and use a fixed lint version.
- Keep application behavior unchanged.

## Review Focus

- Pull requests must run without production secrets or access to oneapp.
- PostgreSQL tests must run, not skip due to a missing TEST_DATABASE_URL.
- Workflow failures must fail the job and stop later steps.
- Built binaries must show help without connecting to Telegram or OpenAI.
- New commits must cancel obsolete CI runs without cancelling another pull request.

### Task 1: Add CI and verify it in GitHub

**Files:**
- Create: `.github/workflows/ci.yml` for CI triggers, permissions and jobs.
- Modify: `README.md` to document CI behavior.
- Modify: `internal/adapters/openai/prompt_test.go` to fix the old identity assertion.

**Interfaces:**
- Consumes: `make test`, `make format-check`, `make test-integration`, `make build`, and the existing PostgreSQL test helpers.
- Produces: GitHub check jobs for code checks and PostgreSQL integration tests.

- [ ] Step 1: Run the current checks. Confirm TestEmbeddedPrompt fails because it expects Apartbot while the embedded prompt already says Wohnzilla.
- [ ] Step 2: Change only the identity assertion to Wohnzilla. Run TestEmbeddedPrompt and confirm it passes.
- [ ] Step 3: Add the workflow. Use read-only repository permissions, no saved checkout credentials, bounded jobs and per-ref concurrency. Use the Go version in go.mod and golangci-lint v2.14.0. Run formatting, go vet, race tests, lint, builds and both --help commands. Set TEST_DATABASE_URL only in the PostgreSQL job, with health checks and a temporary service database.
- [ ] Step 4: Document the triggers, check jobs and absence of deployment in README.
- [ ] Step 5: Run actionlint, make check, go vet, make build and binary help checks. Run make test-integration against a separate temporary PostgreSQL database.
- [ ] Step 6: Commit the intended changes. Request a fresh branch review and resolve important findings.
- [ ] Step 7: Push the feature branch and open a pull request. Wait for both real GitHub jobs to pass. Leave merging to user review.

**Expected:** All local checks and both GitHub jobs pass. No production configuration, data or service changes.
