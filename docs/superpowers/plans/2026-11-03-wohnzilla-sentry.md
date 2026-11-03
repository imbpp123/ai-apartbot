# Wohnzilla Sentry Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Capture application errors and panics in the Wohnzilla Sentry project with build information and no conversation data.

**Architecture:** One monitoring package owns the SDK, an error-level slog handler and panic recovery. It sends only fixed operation names and scrubbed code frames. Each application-owned goroutine recovers, captures, flushes with a limit and rethrows panics. SDK initialization happens after help/version parsing and before application configuration.

**Tech Stack:** Go, sentry-go, slog, existing Docker build and CI.

**Spec:** Approved release plan stage 4. PR #2 is merged. Create wohnzilla in botskynet; capture errors and panics, environment and release. Exclude tokens, session data, chat identifiers and message content. Confirm a real event from the built application. Production deployment and deployment registration belong to later deployment stages.

## Global Constraints

- Optional SENTRY_DSN; empty disables monitoring.
- SENTRY_ENVIRONMENT defaults to development; supported values are development, staging, production and verification.
- Release name is wohnzilla@<build version>; commit is a separate tag.
- Help and version must not read monitoring settings or connect to Sentry.
- Preserve local logs and panic crash behavior. Flush is bounded to five seconds.
- No AI tracing, user data, breadcrumbs, request data, raw error or panic values, arbitrary log fields, local variables or absolute paths in sent events.
- Keep normal tests offline and deterministic. Add only the official SDK dependency.
- Do not deploy or publish a release in this stage.

## Review Focus

- Data cannot escape through scope fields, exception values, code context, frame variables or attachments.
- Panics from owned goroutines are captured in that goroutine and remain fatal.
- Disabled or unavailable Sentry does not prevent normal runtime; invalid explicit configuration fails with a safe message.
- Shutdown restores global logger/client state and bounds network flushing.
- The actual image sends the event with readable app frames and exact release/environment/build tags.

### Task 1: Add and verify monitoring

**Files:**
- Create: internal/observability monitoring, slog handler, privacy policy and unit tests.
- Modify: cmd/apartbot startup and tests for setup before application configuration.
- Modify: application and adapter goroutine entry points with panic recovery; architecture rules and docs for the new package.
- Modify: go.mod, go.sum, .env.example and README.

**Interfaces:**
- Consumes: slog error records, build version/commit, SENTRY_DSN and SENTRY_ENVIRONMENT.
- Produces: Setup(Config) (func(), error) for the command and Recover() for owned goroutines.

- [ ] Step 1: Add deterministic tests for disabled/invalid configuration, capture levels, safe operation names, metadata, privacy stripping, logger forwarding, panic rethrow/flush and concurrent events. Run them failing before implementation.
- [ ] Step 2: Implement the monitoring boundary and wire startup and owned goroutines. Run the focused tests and full checks.
- [ ] Step 3: Document settings, payload limits, goroutine coverage and release names. Keep the DSN only in an ignored private verification file.
- [ ] Step 4: Build a versioned image. Run it with only the verification DSN/environment so real configuration failure goes through normal startup. Confirm the issue, release, environment and source frames through Sentry MCP.
- [ ] Step 5: Commit, request independent review, push a PR and verify all GitHub checks. No merge without instruction.

**Expected:** Offline checks pass; a real safe event is visible in wohnzilla. Server and deployment remain unchanged.
