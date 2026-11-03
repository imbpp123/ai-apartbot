# Sentry Logs Implementation Plan

> Execute in this session with test-driven-development and one final code review.

**Goal:** Show the production application's INFO, WARN and ERROR records in Sentry Logs, then release and deploy v1.0.1.

**Architecture:** Extend the existing slog handler with the installed Sentry logger. Keep error events and local output. Rebuild exported logs from approved event names and build metadata; discard arbitrary attributes and user context. No new dependency or database change.

**Spec:** The user requested Sentry Logs, a release and production deployment. Export INFO and higher whenever SENTRY_DSN is configured. Exclude DEBUG, credentials, messages and user/chat identifiers. Keep existing error/panic behavior and bounded shutdown flushing.

**Approach:** Use the existing handler and SDK. A second logging integration adds a dependency and duplicates the existing error handler; a server collector adds infrastructure without a need.

## Task 1: Export safe application logs

**Files:** internal/observability/{handler.go,monitor.go,privacy.go,monitor_test.go,logs_test.go}; docs/{configuration.md,architecture.md,deployment.md}.

**Interfaces:** Setup(Config) remains unchanged. The handler sends records through sentry.Logger; BeforeSendLog applies the export policy.

- [ ] Add failing tests for INFO/WARN/ERROR export, DEBUG exclusion, local level independence, local write failure, grouped attributes, concurrent writes, shutdown flush and private SDK/scope fields.
- [ ] Run go test ./internal/observability and confirm missing-export failures.
- [ ] Add the logger to the existing handler and a BeforeSendLog sanitizer with approved event names and fixed release/environment/commit metadata.
- [ ] Keep arbitrary attributes local; unknown remote bodies become Application log.
- [ ] Update monitoring and operations documentation.
- [ ] Run make check, go vet ./..., make build, and exercise the built CLI against a local Sentry envelope receiver with invalid application configuration.
- [ ] Review the whole diff and fix important findings with regression tests.

## Review focus

- Local logging failure or a restrictive local level must not suppress Sentry records.
- SDK scope, attributes and unknown bodies must not leak private data.
- Error events and panic capture must keep working alongside batched logs.
- Concurrent records must flush before shutdown without races.
- Production must run the released commit and emit actual startup logs into Sentry.

## Task 2: Release and verify production

**Files:** No additional application files. Use the existing CI/release workflow.

**Interfaces:** A published stable GitHub Release on main builds and deploys the exact image digest through the One App runner.

- [ ] Commit, push and open a PR; require all CI jobs to pass.
- [ ] Merge the tested PR and publish v1.0.1 at the merged commit.
- [ ] Wait for the release, image publication and deployment jobs to pass.
- [ ] Read production version, digest, readiness messages and restart/error counts.
- [ ] Search Sentry Logs for production and wohnzilla@v1.0.1; confirm real startup records, levels and build metadata.
- [ ] Report the release, deployment and direct Logs link, including any unverified boundary.
