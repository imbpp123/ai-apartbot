# Wohnzilla Production Build Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Build a versioned Linux image for Wohnzilla and prepare stable release publication without deployment.

**Architecture:** One non-root image contains the bot and migration binary from the same source. Build flags set version and commit. Production Compose uses the server PostgreSQL and a separate session directory. A release workflow checks the source, builds the image, tests its entry points and publishes it to GHCR.

**Tech Stack:** Go from go.mod, Docker BuildKit, distroless, Compose, Bash, GitHub Actions and GHCR.

**Spec:** Stage 3 of the release plan approved in this chat. PR #1 is merged. All current local settings belong to production, including the acceptance channel. The production database starts empty. No server changes or release publication in this task.

## Global Constraints

- Keep current bot behavior and database migrations unchanged.
- No new Go dependencies.
- Both binaries support --version without credentials or network access.
- Version defaults to dev and commit to unknown for go run.
- Make and Docker set the same version and commit in both binaries.
- Build Linux amd64 for oneapp, with a non-root runtime and no embedded secrets.
- Keep the session outside the image. Do not add a production PostgreSQL container.
- Publish only stable release tags vX.Y.Z after CI passes. Do not deploy.
- Pin third-party actions and the runtime base image.

## Review Focus

- Version and help must not start either Telegram client or connect to PostgreSQL.
- Invalid tags, prereleases and untrusted tag text must not publish images.
- Local env files, sessions and Git metadata must stay outside the build context.
- The non-root image must run the embedded migrations against a fresh database.
- Production Compose must require an explicit image and existing configuration and session paths.

### Task 1: Build and verify versioned production artifacts

**Files:**
- Modify: cmd/apartbot/main.go, cmd/apartbot/main_test.go, cmd/migrate/main.go, cmd/migrate/main_test.go for build information.
- Modify: Makefile for version flags, image build and release-tag tests.
- Create: Dockerfile, .dockerignore and compose.production.yaml.
- Create: scripts/check-release-version.sh and scripts/check-release-version_test.sh.
- Modify: .github/workflows/ci.yml for reusable CI and image entry-point checks.
- Create: .github/workflows/release.yml for stable release publication.
- Modify: README.md for build, version and production commands.

**Interfaces:**
- Consumes: existing build and test commands; server Linux amd64 and PostgreSQL.
- Produces: --version on both binaries; make image VERSION=... COMMIT=... IMAGE=...; production Compose inputs WOHNZILLA_IMAGE, WOHNZILLA_ENV_FILE and WOHNZILLA_SESSION_DIR; a GHCR digest after a future published release.

- [ ] Step 1: Add CLI version tests and startup log expectations. Run them and confirm failure before implementation. Add release-tag tests for valid, invalid, missing, extra and unsafe arguments; confirm failure before the validator exists.
- [ ] Step 2: Add version flags and startup fields. Add the small release-tag validator. Run focused tests and confirm success.
- [ ] Step 3: Add Make build flags, Dockerfile, build-context allowlist and production Compose. Use a static non-root runtime with CA certificates and an explicit session path.
- [ ] Step 4: Extend CI with the image build and entry-point checks. Add stable release publication after reusable CI, using the event commit, version and commit tags, and record the digest in the run summary.
- [ ] Step 5: Document commands, required paths, Linux host networking and the distinction between image publication and deployment.
- [ ] Step 6: Run make check, go vet, actionlint, a custom version build, production Compose validation and a real Linux amd64 image build. Run both image CLIs and migrations against an isolated fresh PostgreSQL database. Confirm startup logs contain the build version and stop at missing configuration without contacting production.
- [ ] Step 7: Commit, request independent review, fix important findings, push a feature PR and verify all GitHub CI jobs. Do not create a release or merge this PR without user instruction.

**Expected:** Local and GitHub checks pass. The actual image reports its exact version and commit and applies embedded migrations. Production and GHCR remain unchanged until the release stage.
