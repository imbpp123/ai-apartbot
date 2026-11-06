# Listing Notification Layout Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Remove the listing heading and plain URL from notification text, and use a short localized listing button.

**Architecture:** Keep text rendering and URL actions in the existing service. Update both built-in button labels and catalog labels. The Telegram sender already creates URL buttons and needs no production change.

**Tech Stack:** Existing Go module, translation catalogs and Telegram adapter. No new dependencies.

**Spec:** [Requirements and preview](#requirements-and-preview), based on the user's request on 2026-11-04. This document is a plan only.

## Requirements and Preview

- Remove the heading in every notification language: `Новое объявление`, `New apartment`, `Neues Wohnungsangebot`, and generated equivalents.
- Remove the plain listing URL and the empty lines before it from the message body. Keep the URL in the listing button.
- Use `Перейти` for Russian. Proposed equivalents are `View listing` for English and `Zum Angebot` for German. Other languages translate the English catalog value.
- Keep the current field order, values, warning conditions and Google Maps button.
- Assumption: apply the layout to new deliveries. Do not edit messages already sent to Telegram.
- Parsed acceptance reports use the shared listing body and button labels. Keep their separate report heading and status.

Expected Russian message:

```text
Срок аренды: долгосрочная
Комнаты: 3
Цена: €704
Адрес: Erich-Kästner-Straße 51, Hellersdorf, Berlin

[ Перейти ] [ Google Maps ]
```

The last row represents existing inline URL buttons, not message text.

## Global Constraints

- Preserve current uncommitted changes, including the language catalog work.
- Change presentation only. Keep matching, source limits, notification storage and delivery rules.
- Keep existing signatures and the `n0` catalog key; stop rendering the heading without changing the catalog schema.
- Keep the 4,096 UTF-16 unit text limit, address shortening and warnings. Listing URLs no longer consume the text budget.
- Do not add a migration, dependency or new service. Do not commit, push, deploy or send live messages as part of this plan.

## Review Focus

- A saved catalog could keep an old button label: test loading an old version and using the new English fallback.
- A long Unicode address could lose warnings during shortening: test valid UTF-8, the UTF-16 limit and both warnings.
- A long URL could still affect the body limit: assert that changing only the URL does not change compacted text.
- An acceptance report could lose its status or gain a duplicate URL: verify the report wrapper and parsed body separately.
- Correct formatter output alone does not prove delivery: check the outgoing Telegram `sendMessage` request and inline URL buttons.

## Task 1: Update Layout and Verify Delivery

**Production files:** Modify `internal/service/notification_text.go` and `internal/service/translation_text.go`.

**Test files:** Modify `internal/service/notification_text_test.go`, `internal/service/translation_text_test.go`, `internal/service/translations_test.go`, `internal/service/acceptance_processor_test.go` and `internal/adapters/telegrambot/notification_test.go`. Add missing-URL label coverage in `internal/service/notification_links_test.go` if needed. Extend `internal/adapters/openai/translation_test.go` for catalog version identity.

**Documentation:** Update the notification description and button names in `docs/usage.md`.

**Interfaces:** Keep `formatNotification`, `compactNotification`, `compactNotificationLimit`, `notificationLinks` and `EnglishCatalog` signatures. Delivery remains `NotificationDelivery.ProcessOne` → `Runtime.SendNotification` → Telegram `sendMessage`.

- [ ] Update `TestNotificationText` to assert the exact four-field body for en/ru/de, no heading, no URL and no trailing blank lines. Keep long/short period, warnings, catalog rendering and English fallback coverage.
- [ ] Update `TestCompactNotificationPreservesLinkAndWarnings` to cover the new text-only budget. Assert valid UTF-8, at most 4,096 UTF-16 units, ellipsis for a long emoji address and preserved warnings. Replace the old oversized-URL error expectation with unchanged text for a changed URL; retain `message_too_long` coverage using a limit smaller than the fixed fields.
- [ ] Extend `TestCatalogNotificationButtons` to assert `Перейти`, `View listing`, `Zum Angebot`, English fallback and a generated language. Assert the listing URL and Google Maps action remain intact; keep empty-URL behavior.
- [ ] Extend `TestTranslationRequestUsesSchemaAndNoTools` to inspect the English `openListing` source value. Add `TestTranslationVersionTracksListingButtonLabel` by computing the previous catalog hash with `openListing = "Open listing"` and asserting it differs from `TranslationVersion()`. Use the existing version/reload fixture to assert old-version catalogs are not loaded and lookup falls back to the new English label.
- [ ] Extend `TestAcceptanceReportsEveryOutcome` and `TestNotificationDeliverySendsListingButtons`: normal parsed bodies have no heading or plain listing URL; parsed acceptance reports retain their report header/status and use `Перейти`; ignored/review reports keep their current behavior. Inspect the captured outgoing request, not only a formatter result.
- [ ] Run `go test ./internal/service ./internal/adapters/openai ./internal/adapters/telegrambot` and confirm the new expectations fail before production changes.
- [ ] In `formatNotification`, render the existing fields and warnings without `labels.title` or the appended URL. Set the three button labels in `notificationLinks` and `builtInCatalog`. Preserve the catalog contract and existing compaction algorithm.
- [ ] Confirm the English source change updates `TranslationVersion()` automatically. Do not delete saved catalogs or call a translation model during notification delivery. New-language regeneration remains on the existing filter-preparation path.
- [ ] Update `docs/usage.md` to describe the four-field body, optional warnings and listing URL available through the localized button.
- [ ] Run the focused test command again, then `make check`, `go vet ./...` and `make build`. Expected: all available checks pass; report missing tools/services or failures separately. Format only modified Go files.
- [ ] Review the final diff against the initial Git state. Only the intended presentation, test and documentation changes belong to this task. A live Telegram visual check remains unverified unless a separate test bot/session is available and its use is authorized.


## Execution Notes

- User approved implementation and deployment on 2026-11-04. This overrides the plan-only restriction on commit, push and deploy.
- Ruling: build the release from a clean copy of current `origin/main` at `57fb5b1`. The original checkout has unrelated uncommitted catalog work; do not include that work in the release.
- Applied the same layout changes to the original checkout, including its catalog labels and translated-flow tests. Focused service, OpenAI and Telegram tests passed there.
- Ruling: catalog version hash behavior is unchanged and catalogs are absent from the release source. Do not add a duplicate hash implementation test for this presentation change.
- Release branch tests first failed on the old heading and plain URL. Updated stale matching and delivery test expectations to the new fields. `make check`, `go vet ./...`, `make build` and both binary version commands passed.
- Independent review found no issues. PR: https://github.com/imbpp123/ai-apartbot/pull/9.
- PostgreSQL integration and production image checks run in GitHub CI. Live Telegram visual inspection has not been performed.

- PR #9 merged as `047f29729544b5d2424fd0fdfc105a58035f4c57`. Release `v1.0.3` deployed successfully through workflow https://github.com/imbpp123/ai-apartbot/actions/runs/41837451220.
- Release CI passed code checks, PostgreSQL integration and production image checks. Sentry production logs for `wohnzilla@v1.0.3` contain bot/account readiness and source reader startup. Live notification appearance in the Telegram client remains unverified.
