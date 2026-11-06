# Language Catalogs Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Generate and save one shared translation catalog per language and version, then render filter summaries and listing notifications in Go with English fallback.

**Architecture:** A service owns validated catalogs and an in-memory lookup. PostgreSQL stores catalogs across restarts. OpenAI generates a missing catalog during filter preparation; matching and delivery only use the in-memory lookup and never call the model. App assembly shares one catalog service across these paths.

**Tech Stack:** Existing Go, PostgreSQL/pgx, OpenAI Responses API, Goose migrations and test tools. No new dependencies.

**Spec:** The user's request and the requirements below. This is a proposed implementation plan; application code has not been changed.

## Requirements and Decisions

- Cover notification labels, rental periods, paywall/exchange warnings, filter labels, unrestricted values and complete range phrases.
- Include the short activation prompt and its result messages so a translated summary can complete the existing confirmation flow. Do not translate the rest of the bot in this task.
- Keep the message layout, conditions, numbers, prices, addresses, districts and URLs under application control. Do not send user filters or listing data to the translation model.
- Use a fixed JSON object of text keys. Range phrases use named parameters: `{min}`, `{max}`. Do not execute model output as a Go template or format string.
- Preserve range semantics: minimum inclusive, maximum exclusive. Translate full phrases, not isolated comparison words. Keep current number formatting; full locale-specific number formatting is outside this task.
- Keep built-in English as the complete fallback. Reuse the existing Russian and German texts as initial known catalogs, save them through the same repository, and generate other languages on demand. Do not spend model requests translating text already available in the code.
- Normalize language tags to lowercase with hyphens and trim surrounding spaces. Accept common tags matching `^[a-z]{2,3}(-[a-z0-9]{2,8})*$`, with a maximum length of 63 bytes. This is an explicit supported subset, not a full BCP 47 parser. Reject malformed tool arguments; empty legacy stored language uses English.
- Preserve region/script distinctions, for example `pt` versus `pt-br`. Use the conversation language supplied by `prepare_activation`, rather than only Telegram's account language.
- Keep language as filter metadata, excluded from condition equality. Preserve the requested language when generation falls back, so a later successful preparation can retry it.
- English `yes/y/no/n` remain trusted application commands for every language. Keep current Russian/German aliases. New languages use a localized prompt with application-supplied literal `yes/no`; generated text cannot define confirmation commands or grant activation permission.
- A successful catalog is reused by every user and after restart. Do not cache English fallback as a successful translation for another language.
- Version catalogs using a hash of the English source, key/parameter contract and translation prompt. A new version is a cache miss; old catalogs can remain stored.
- The application currently runs one process. Coalesce concurrent generation for the same language/version in that process. Do not claim exactly one paid request across crashes or failed attempts; those may retry. Multi-replica coordination is outside this task.
- Load catalogs of the current version before starting workers. A load failure logs a safe warning and leaves known built-ins available; preparation can still read/recover a requested catalog later. No database access or model generation occurs inside matching/delivery formatting callbacks.

## Approaches

1. Static translations: predictable, but adding languages needs code changes.
2. Generate every message: repeats cost and latency and allows inconsistent output.
3. Shared saved catalogs: the user selected this approach. Validate once, save once per successful language/version, and format each message in Go.

## Global Constraints

- Every stored catalog has `id UUID PRIMARY KEY` and domain `ID uuid.UUID`; generate the UUID in application code, without a database ID default.
- Keep `(language, version)` unique. A conflicting insert returns the stored winner, preserving its ID and content.
- Define narrow interfaces in the consuming service package. Repository imports domain only; service imports no implementation packages.
- Do not change matching rules, source freshness, delivery leases, deduplication, or permission rules.
- Add deterministic tests for all non-trivial logic, including failures and cancellation. Do not use real OpenAI or Telegram requests in unit tests.
- Do not edit previously applied migrations or unrelated files. Do not commit, push, deploy or apply migrations to shared databases as part of implementation.

## Review Focus

- Concurrent users request the same new language: one in-flight generation, separate languages remain independent.
- A valid-looking translation loses or changes a range parameter: reject it before saving or rendering.
- A restart or version change loses only memory: reload current saved catalogs; use English for missing versions without calling OpenAI during delivery.
- A filter's language changes while a notification waits: final rendering uses the current active filter's language and preserves all existing delivery checks.
- A new language reaches confirmation: the prompt displays accepted commands, and only a separate recognized user answer can activate the shown snapshot.

## Task 1: Define Catalogs and Pure Rendering

**Files:** Create `internal/domain/translation.go`, `internal/service/translation_text.go` and matching tests. Modify `internal/service/notification_text.go`, `internal/service/filter_summary.go`, `internal/service/activation_text.go` and their tests.

**Interfaces:** Domain `Translation` has `ID uuid.UUID`, `Language string`, `Version string`, and `Texts map[string]string`. Service owns an immutable validated `TextCatalog`, built-in catalogs, language normalization, and named-parameter substitution. Formatters consume a catalog rather than choosing a language with a switch.

- [ ] Write failing tests for complete notification/summary output using English and a fourth-language catalog, then run the affected service tests and confirm the missing behavior.
- [ ] Define fixed keys for notification, summary and activation text. Convert current en/ru/de wording into known catalogs without changing its meaning.
- [ ] Validate exact keys, non-empty values, valid text, per-field length of at most 512 UTF-16 units, and absence of line breaks/control characters. Require exactly the declared named parameters once each; reject extra or malformed parameters. Labels have no parameters. Activation prompt parameters are `{yes}` and `{no}`.
- [ ] Replace `{min}`/`{max}` with Go-formatted integers using literal substitution. Keep warning conditions, URL preservation, UTF-16 notification limits and address shortening in Go.
- [ ] Test one-sided ranges, zero price bounds, two-sided ranges, unrestricted filters, missing keys, unknown keys, empty values, oversized labels, malformed parameters and mutation isolation. Test normalization of ` FR ` and `pt-BR`, plus malformed/oversized tags.
- [ ] Run `go test ./internal/service ./internal/domain` and confirm existing en/ru/de behavior and new catalog behavior.

## Task 2: Persist Catalogs and Open Filter Languages

**Files:** Create `migrations/00018_create_translations.sql`, migration tests, `internal/repository/postgres_translation_repository.go` and tests. Modify `internal/repository/postgres_filter_repository.go`, related repository tests and migration expectations.

**Interfaces:** Service-owned `TranslationStore` exposes `Read(ctx, language, version) (domain.Translation, error)`, `List(ctx, version) ([]domain.Translation, error)`, and `Save(ctx, translation) (domain.Translation, error)`. An absent row returns an empty catalog; a database error remains an error. `Save` returns the persisted winner on a language/version conflict.

- [ ] Write and run failing repository/migration tests for a fourth-language filter, versioned catalog persistence and unique insert behavior.
- [ ] Add the translations table with UUID identity, JSONB texts, non-empty version and unique `(language, version)`. Do not add timestamp fields without a use case.
- [ ] Replace the filters' `en/ru/de` check with the supported normalized language-tag constraint. Remove the repository helper that silently converts all other languages to English.
- [ ] Implement parameterized repository reads/listing/inserts. Reject missing catalog IDs. Preserve errors with wrapping.
- [ ] Test ID preservation on conflict, language/version isolation, restart reads, invalid rows, malformed JSON content and read/write failures. Old filters remain intact. Down migration converts new-language filters to English before restoring the original constraint; document that rollback loses these language selections.
- [ ] Run repository unit tests. Run migration and persistence tests against a disposable PostgreSQL database when available; report unavailable integration checks explicitly.

## Task 3: Generate and Cache Missing Catalogs

**Files:** Create `internal/service/translations.go`, tests, `internal/adapters/openai/translation.go`, tests, and `internal/adapters/openai/prompts/translation.txt`. Modify `internal/adapters/openai/prompt.go`.

**Interfaces:** Service-owned `TranslationGenerator` exposes `Generate(ctx, language) (map[string]string, error)`. `Translations.Load(ctx) error` loads validated current-version catalogs; `Ensure(ctx, language) (TextCatalog, error)` reads/generates/saves a requested catalog; `Lookup(language) TextCatalog` reads memory only and returns English on a miss. Cancellation returns an error; ordinary translation/storage failures return English and log no raw model output.

- [ ] Write failing tests for cache reuse after a new service instance, same-language coalescing, independent languages, cancellation and English fallback.
- [ ] Add a translation-only request with no dialogue tools, user history, filter values or listing data. Request a strict JSON object using the fixed key schema, then apply local validation even when the API reports success.
- [ ] Hash the prompt, source English texts and parameter contract for the version. Apply a maximum 10-second generation budget within the caller's deadline so failed localization does not hold a dialogue indefinitely.
- [ ] Load saved current-version catalogs before workers start. Keep invalid rows out of memory. Populate built-in en/ru/de catalogs; persist ru/de on first preparation without calling the model.
- [ ] For a missing generated language: read storage, generate, validate, assign an application UUID, save, and publish the persisted winner to memory. Use immutable copies and a per-language/version in-flight call. Always release waiters after failure; waiting caller cancellation must not cancel another caller's request.
- [ ] Test incomplete/refused/malformed model responses, unexpected tools, corrupt saved catalogs, save failures, retry after fallback, version invalidation, startup-load failure and canceled waiters. Assert unsuccessful results are never stored as translations.
- [ ] Run `go test -race ./internal/service ./internal/adapters/openai ./internal/repository`.

## Task 4: Connect the User Flow and Delivery

**Files:** Modify `internal/service/filter_service.go`, `internal/service/tools.go`, `internal/service/session.go`, `internal/service/matching_processor.go`, `internal/service/notification_delivery.go`, `internal/adapters/openai/tool_definitions.json`, `internal/adapters/openai/prompts/system.txt`, `internal/adapters/telegrambot/bot.go`, `internal/app/app.go`, `internal/app/telegram.go`, and affected tests.

**Interfaces:** App creates one `Translations` service and loads it before either Telegram client starts. Filter preparation uses `Ensure`; matching and final delivery use only `Lookup`. Sessions keep the exact catalog used for the displayed summary and confirmation prompt until that confirmation completes or is invalidated.

- [ ] Write failing dialogue and delivery tests for `fr` passing through `prepare_activation`, summary display, a separate `yes`, active-filter persistence, matching and final notification rendering.
- [ ] Remove the three-language enum from the tool schema and prompt. Validate/normalize language arguments in Go, retaining rejection of missing, non-string, malformed or extra arguments.
- [ ] Generate/load translations before preparing the filter snapshot. Store the requested normalized notification language even when the displayed catalog falls back to English. Ensure the confirmation prompt uses the same fallback catalog as the summary.
- [ ] Inject the shared catalog lookup into matching and delivery. Retain final current-filter checks after sender waiting. Formatting in these transactional callbacks must be pure memory work.
- [ ] Keep command recognition in Go. New-language prompts explicitly offer `yes/no`; ru/de aliases and existing English aliases remain valid. Generated wording must not change permission ownership or permit activation during preparation.
- [ ] Verify the actual app factory wiring supplies the same catalog service to sessions, matching and delivery; service-only formatter tests do not prove this wiring.
- [ ] Test a language change while waiting, missing catalog at delivery, no generator invocation during notification work, restart reload, version mismatch fallback, changed-filter invalidation and rejected automatic activation.
- [ ] Run affected service, Telegram adapter and app tests with `-race`.

## Task 5: Document and Verify the Shipped Path

**Files:** Update `docs/architecture.md` and `docs/usage.md`. Add focused end-to-end integration coverage in `internal/app` and/or `internal/repository`, using existing fixtures.

- [ ] Document generation timing, versioned shared storage, known language seeds, English fallback, supported tag syntax, fixed confirmation commands and rollback behavior. Keep README short.
- [ ] Test the production dialogue entry point with a controlled OpenAI HTTP response and real test PostgreSQL: request a new language, render a summary, confirm separately and persist the active filter/catalog. Recreate the application services, process a fresh matching source fixture through the real parser/matching path, deliver through the real Telegram adapter with a controlled HTTP endpoint, and assert the outgoing message uses the saved catalog without another translation request.
- [ ] Repeat the flow with generation failure and assert English summary, usable English confirmation and English notification. Reuse the existing recipient, freshness, cancellation, paywall and exchange checks.
- [ ] Run `make check`, `go vet ./...`, `make build`, `./bin/apartbot --help`, and `./bin/migrate --help`. Check formatting only for intended changed files. Run `TEST_DATABASE_URL=... make test-integration` against a disposable test database.
- [ ] Report commands and results. Distinguish controlled HTTP coverage from an optional live test with a separate test bot; do not start the production token/session locally. Report linguistic quality as unverified for languages without a human review.

## Acceptance Criteria

- A language such as French works from `prepare_activation` through saved active filter and outgoing notification, without a code change for that language.
- The first successful generation is saved once per language/version and reused across users and restarts. English and existing known ru/de texts do not need a model request.
- Missing/invalid/unavailable translations produce complete English messages and do not silently change filter conditions or activate a filter.
- Numbers, range boundaries, addresses, links and warnings remain application-controlled. Final delivery preserves all existing expiry and recipient checks.
- Notification processing never calls OpenAI. A correctly parsed catalog cannot prove linguistic accuracy; that remains an explicit limit.
- No application code is changed until the user has reviewed this plan. No commits or deployment are included in this plan.

## Execution Record

- Implemented catalog validation/rendering, shared generation/cache, PostgreSQL storage, migration, app wiring, summaries and final notification rendering.
- Existing listing and Google Maps buttons are preserved. `openListing` is translated and limited to 64 UTF-16 units; Google Maps is a fixed product name. Both URLs remain application-generated.
- Review found inconsistent language normalization in ActivationSummary. Added a failing regression test and returned the normalized stored language; the test then passed.
- Added a real in-flight waiter cancellation test using an observed context, with one generator call. Existing tests cover fallback retries, version reload and immutable lookup.
- Verification: `make check` (race tests, script tests, lint, formatting), `go vet ./...`, `make build`, both binary help entry points, and PostgreSQL `make test-integration` passed. Three unrelated server tests skip without their optional container settings.
- Ruling: controlled entry-point coverage is split between app factory/dialogue, OpenAI HTTP request, real PostgreSQL persistence/migration, and Telegram HTTP adapter tests. A single combined live Telegram/OpenAI scenario was not run. This does not verify model translation quality or live credentials.
- No commits, shared migrations, deployment or production Telegram session use.
