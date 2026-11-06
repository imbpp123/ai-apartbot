# Locality-only Search Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Use Berlin localities (Ortsteile), such as Prenzlauer Berg, as the only location choices in apartment search.

**Architecture:** Keep the current `location` string array in filters, but validate its values against localities. Parse and persist `Listing.Locality` instead of reducing an address to a district. Match the selected localities directly in the existing domain matcher and delivery recheck.

**Tech Stack:** The existing Go module, PostgreSQL, embedded OpenAI tool schemas and Telegram pipeline. No new dependencies or external geography service.

**Spec:** [Behavior and scope](#behavior-and-scope), based on the user's request and corrections on 2026-11-04. The user approved implementation and production deployment on 2026-11-04. Live test messages remain outside this execution.

## Behavior and Scope

- Only official Ortsteile are selectable. There is no district mode, mixed district/locality selection, or fallback to a parent district.
- Use the existing 97-locality directory in `internal/domain/district.go` as the starting data. Its district grouping is useful only as address-parsing metadata, not as a search condition.
- Canonical filter values are German locality names: `Prenzlauer Berg`, `Wedding`, `Friedenau`, and so on. No prefixes or new filter fields are needed.
- Preserve `ApartmentFilter.Location []string`, the `location` JSON property and `filters.location TEXT[]`. `null` means all Berlin; an empty non-null array is invalid. Selected localities are alternatives; other conditions still combine with AND.
- Existing names that are also localities, such as `Pankow`, immediately take their new locality meaning. The user explicitly accepts this behavior because there is only one current user.
- Existing district names that are not localities, such as `Friedrichshain-Kreuzberg`, become invalid. Replace them through the normal filter dialogue. Do not add a compatibility layer, expand them into all children, reset filters automatically, or build a special migration for filter preferences.
- A listing must have a known selected locality to pass a location condition. Missing or ambiguous locality means `insufficient_data`; another known locality means `not_matched`. A filter without a location condition can still accept a listing whose locality is unknown.
- `Pankow` in a new search means the Ortsteil Pankow. A request for a whole district is unsupported; explain that the user can choose individual localities. Unknown Kiez names, informal areas, street-based search, polygons and radius search are outside this change.
- The screenshot's capability question should receive an accurate answer about support. Asking whether a place is supported does not itself authorize saving a new condition.

Example dialogue:

```text
User: Хочу только Пренцлауэр-Берг.
Saved location: ["Prenzlauer Berg"]
Summary: Части районов: Prenzlauer Berg
```

The normal separate confirmation is still required before activation.

### Matching Contract

All examples assume the other conditions match.

| Selected localities | Parsed locality | Result |
| --- | --- | --- |
| Prenzlauer Berg | Prenzlauer Berg | matched |
| Prenzlauer Berg | Weißensee | not_matched / locality |
| Pankow | Prenzlauer Berg | not_matched / locality |
| Pankow | Pankow | matched |
| Wedding, Prenzlauer Berg | Wedding | matched |
| Prenzlauer Berg | unknown; only district Pankow is reported | insufficient_data / unknown_locality |
| any non-empty valid selection | unknown or conflicting | insufficient_data / unknown_locality |
| null | unknown | matched |
| Friedrichshain-Kreuzberg | any | insufficient_data / invalid_filter |

### Address Contract

- Recognize full locality components, normalized whitespace/case, `Berlin-` prefixes, and explicit `(Ortsteil)` markers.
- Recognize a full locality followed by its correct parent, for example `Französisch Buchholz (Pankow)` and `Pankow (Pankow)`.
- An unmarked name shared by a district and locality, such as `Mitte, Berlin` or `Pankow, Berlin`, is ambiguous source data. Leave the listing locality unknown unless the supported source format supplies explicit locality evidence. A user's filter selection is a different boundary and already means a locality.
- A clear locality plus its consistent parent, for example `Mitte, Wedding, Berlin`, identifies Wedding. Multiple different locality candidates or a conflicting parent produce unknown locality.
- Do not identify a locality from a street substring: `Am Prenzlauer Berg 1, Berlin` remains unknown. Do not infer geography from a postcode, model output or a property-page request.
- Keep the reported address unchanged for notification text and Maps links. Initial support uses the source message address; extending preview extraction is outside this change.

## Current Code and File Responsibilities

- `internal/domain/district.go` already knows the localities, but `DistrictFromAddress` returns their parent. Replace it with locality lookup and address extraction.
- `internal/domain/filter.go` restricts `Location` to `Districts()`. Keep its existing clone, equality and set behavior while replacing the accepted catalog.
- `internal/domain/listing.go` and `matching.go` store and compare `District`. Replace that field and comparison with `Locality`.
- `internal/adapters/berlinflats/parser.go` is the production extraction entry point. Its current parser version is `4`.
- `internal/repository/postgres_listing_repository.go`, `postgres_matching_repository.go` and `postgres_notification_delivery.go` write/read listing geography. All three must change together.
- `internal/adapters/openai/tool_definitions.json` and the system/introduction prompts expose district-only choices. The service patch decoder already accepts string arrays and needs no new field.
- `internal/service/filter_summary.go`, `activation_text.go` and translation catalogs own user-visible location labels. The current checkout includes unfinished translation work; preserve it.
- `internal/service/acceptance_processor.go` translates mismatch reason codes. Acceptance and normal delivery must use the same locality matcher.

## Global Constraints

- Preserve the existing dirty working tree. The user approved production release and migration 00017. Build the release from clean main without the unrelated draft translation feature. Do not send live test messages.
- Use the Go version and check commands documented by the project. Keep package boundaries and application-generated UUID rules.
- Keep source freshness at five minutes, retention at one calendar month, and the current URL deduplication and confirmation rules.
- Do not introduce area filtering, arbitrary neighborhood boundaries, geocoding, a new service or a new dependency.
- Keep `MatchListing(Listing, ApartmentFilter) MatchResult` and `Parser.Parse(SourceMessage) (Listing, error)` signatures.
- District metadata may disambiguate source addresses. It must never decide that a listing matches a selected locality.
- Do not preserve old district-search semantics. The user explicitly accepts existing filter names taking locality meanings.

## Review Focus

- A shared district/locality name could create a false exact match: test ambiguous source addresses separately from explicit locality selections.
- Updating only the tool enum could leave the parser collapsing names: test a raw source message through parsing, storage, matching and delivery.
- A second SELECT could silently omit locality: test both matching reads and final delivery reads against PostgreSQL.
- An old saved translation could continue advertising districts: test catalog version changes, reload and fallback.
- A pending notification could bypass a narrower current filter: test the final recheck after changing from Pankow to Prenzlauer Berg.

## Task 1: Replace District Matching Through the Storage Boundary

**Production files:** Rename `internal/domain/district.go` to `internal/domain/locality.go`; modify `internal/domain/filter.go`, `listing.go`, `matching.go`, `internal/adapters/berlinflats/parser.go`, and the three listing repository files listed above.

**Migration:** Create the next unused numbered migration, currently `migrations/00017_use_listing_localities.sql`. Never edit applied migrations or overwrite the existing translation migration.

**Tests:** Rename `internal/domain/district_test.go` to `locality_test.go`; extend `filter_test.go`, `listing_test.go`, `matching_test.go`, `internal/adapters/berlinflats/parser_test.go`, the three affected repository unit-test files, and `internal/repository/listing_pipeline_integration_test.go`. Create `migrations/localities_test.go`; update migration lifecycle expectations and pin `migrations/translations_test.go` to its own migration version where needed. Update existing affected fixtures from district fields/values to locality fields/values.

**Interfaces:** Introduce `domain.Localities() []string`, returning a sorted independent slice of canonical names, and `domain.LocalityFromAddress(address string) string`, returning an empty string when uncertain. Replace `Listing.District string` with `Listing.Locality string`. Remove `Districts()` and `DistrictFromAddress()` after replacing their consumers. Keep supporting lookup helpers private.

- [x] Add `TestLocalities` for the complete existing catalog: 97 unique names, sorted output, copy isolation, inclusion of Prenzlauer Berg/Wedding/Friedenau/Schlachtensee, and exclusion of Friedrichshain-Kreuzberg and Tempelhof-Schöneberg. Check the directory against the official sources linked below during implementation.
- [x] Add table-driven address tests for every case in the Address Contract, including casing, repeated spaces, umlauts, `(Ortsteil)`, correct/incorrect parent pairs and unrelated streets. Assert unknown for unmarked shared names.
- [x] Update filter and listing validation tests: known localities pass; district-only composite names and unknown values fail; unknown listing locality is allowed. Preserve omission/null/replacement, deduplication, clone isolation and equality behavior.
- [x] Implement every row in the Matching Contract as a deterministic matcher test. Keep existing period, rooms, price and invalid-listing coverage.
- [x] Add parser tests starting from complete BerlinFlatsBot messages. Assert the actual resulting `Locality`, not a field manually inserted by a fixture. Keep unknown geography as a valid listing with an empty locality.
- [x] Run `go test ./internal/domain ./internal/adapters/berlinflats` to confirm the new expectations fail. Then implement the locality catalog/extractor, validation and exact matching. Use reason codes `locality` and `unknown_locality`.
- [x] Update the parser to assign `LocalityFromAddress(listing.Address)` and bump its version from `4` to `5`, or the next value if the source changes before execution.
- [x] Add migration and repository tests for the renamed column, round trips, stable IDs, error propagation and locality available at both matching and delivery boundaries. First run them against the old implementation to confirm failure.
- [x] In one migration, rename `listings.district` to `locality` and clear existing derived values to `''`. A stored district is not evidence of a locality. Do not change `filters.location`, source text, listing IDs or parse-result IDs. New parser versions reprocess only messages still inside the existing freshness window.
- [x] Make the Down migration rename the column back and clear the derived values again. This is a schema rollback, not restoration of district-search semantics; no filter conversion is promised. Test Up/Down and the untouched filter arrays explicitly.
- [x] Update listing INSERT/upsert, matching SELECT/Scan and delivery SELECT/Scan together. Do not leave a query reading/writing the old district column. Add no filter storage interface or column.
- [x] Run `go test ./internal/domain ./internal/adapters/berlinflats ./internal/repository ./migrations`. Run the same PostgreSQL-dependent coverage with a disposable `TEST_DATABASE_URL`; without it, record those tests as unverified, not passed.

## Task 2: Expose Only Localities in the Dialogue

**Production files:** Modify `internal/adapters/openai/tool_definitions.json`, `prompts/system.txt`, `prompts/introduction.txt`, `internal/service/activation_text.go` and `filter_summary.go` only where needed. Update `translation_text.go` if the current catalog contract needs a change; do not build a new translation mechanism.

**Tests:** Extend `internal/adapters/openai/tool_definitions_test.go`, relevant prompt/translation tests, and `internal/service/filter_summary_test.go`, `tools_test.go`, `filter_service_test.go`, `session_test.go` and `translations_test.go`.

**Interfaces:** Keep the four dialogue tools and their field names. The `location` enum must equal `domain.Localities()`. Existing save/read/prepare/activate interfaces remain unchanged.

- [x] Change the tool enum contract test to compare with `domain.Localities()`. Test that known localities are accepted and a composite district name is rejected by the service even if a model submits it.
- [x] Add summary assertions for Russian `Части районов`, German `Ortsteile` and English `Localities`. Show canonical locality names; `Pankow` must be described as an Ortsteil. Preserve all-Berlin wording for null geography.
- [x] Add tool/session tests for replacing location with `["Prenzlauer Berg"]`, adding Wedding, removing location with null, rejecting an empty list and replacing a now-invalid legacy composite district selection. Invalid updates must not change stored filters.
- [x] Test that a locality change invalidates the prepared summary, keeps the old active filter until confirmation, and requires a new separate confirmation. A restored value still needs a new summary under existing revision rules.
- [x] Run `go test ./internal/service ./internal/adapters/openai` and confirm the changed expectations fail before production edits.
- [x] Update the schema and prompts to offer only Ortsteile, save canonical names, and never replace Prenzlauer Berg with Pankow. A request containing “only” replaces the location list; an explicit addition preserves the other selected localities after `read_filter`. Explain unsupported informal areas or whole-district requests without silently mapping them to another place.
- [x] Update summary labels through the existing catalog mechanism. The changed English source automatically changes `TranslationVersion()` in the current checkout. Test that old-version catalogs do not override the new labels and that fallback works; do not translate names or generate translations during delivery.
- [x] Keep capability questions read-only and preserve the application's activation gate. Scripted model tests verify orchestration; they do not prove that the real model understands Russian place names.
- [x] Run the focused tests again. No production change to `filter_patch.go` or the filter repository is needed unless verification finds a concrete defect.

## Task 3: Verify the Full Pipeline and Document the New Rules

**Production file:** Update locality reason descriptions in `internal/service/acceptance_processor.go`.

**Tests:** Extend `internal/service/acceptance_processor_test.go`, `matching_processor_test.go`, `notification_delivery_test.go`, `internal/repository/matching_pipeline_integration_test.go`, `notification_delivery_integration_test.go` and `acceptance_integration_test.go`. Exercise the existing outgoing Telegram request test in `internal/adapters/telegrambot/notification_test.go` where required.

**Documentation:** Update `docs/usage.md` and `docs/architecture.md`; keep README short.

**Interfaces:** Continue using `ListingProcessor.Process` → PostgreSQL → `MatchingProcessor.Process` → `NotificationDelivery.ProcessOne`. Acceptance uses the same parser and `MatchListing` through its existing entry point.

- [x] Add `TestLocalityPipelineFromSourceMessage`: save fresh raw Prenzlauer Berg, Weißensee and explicit Pankow-locality messages with different URLs; invoke the real parser, repository and matching services. A Prenzlauer Berg subscriber gets only that locality. Assert the stored locality, filter snapshot and outgoing delivery, not only the prepared text.
- [x] Include an ambiguous district-only message: it creates no normal notification for a locality-constrained filter. Acceptance must report `insufficient_data / unknown_locality`; a known other locality reports `not_matched / locality` with clear Russian explanations.
- [x] Add a delivery-recheck test: queue an explicit Pankow-locality listing, change the active filter to Prenzlauer Berg, then call `ProcessOne`. The queued listing must be cancelled and never sent. An unchanged matching listing still sends through the normal Telegram request path.
- [x] Cover parser-version reprocessing inside the freshness window, no replay of expired messages, stable listing IDs and existing URL deduplication. Do not fill locality from a parent field in fixtures to make these tests pass.
- [x] Update only the acceptance reason labels and any pipeline wiring proven necessary by these tests. The existing shared matcher should already enforce the new rule during delivery.
- [x] Document locality-only choices, OR semantics, missing-location behavior, shared names and the accepted reinterpretation of existing filters. Remove district-only instructions and describe the one-time replacement of invalid old selections through normal dialogue.
- [x] Format only changed Go files. Run `make check`, `go vet ./...` and `make build`. With a disposable PostgreSQL database, run `TEST_DATABASE_URL='<test connection>' make test-integration`. Record any skipped service-dependent checks separately.
- [x] Before releasing, stop the old process, apply the migration and start the matching new binary. Do not run old and new binaries against the renamed column at the same time. No historical notification recovery is promised across this transition.
- [ ] On an authorized test bot/session, use the real model with `Хочу только Пренцлауэр-Берг`, review the summary, confirm separately, restart and verify the saved choice. Also check `Панков` and a capability-only question. Post fresh representative messages to the configured acceptance channel and verify the results above. Until performed, real model interpretation and live Telegram behavior remain explicitly unverified.
- [x] Review the final diff against the original dirty state. Deliver only the locality change, its tests and documentation; report changed files, checks and remaining limits.

## Sources

- [Berlin Pankow: official locality directory](https://www.berlin.de/ba-pankow/ueber-den-bezirk/ortsteile/) confirms that Prenzlauer Berg is an Ortsteil within Pankow.
- [Berlin Mietspiegel 2024: district and locality directory](https://www.berlin.de/sen/wohnen/_assets/service/strassenverzeichnis-zum-mietspiegel-2024.pdf) provides the names and parent grouping used by the existing catalog. It is a catalog reference, not a rent-filter requirement.
- [Berlin Open Data: ALKIS Ortsteile](https://daten.berlin.de/datensaetze/alkis-berlin-ortsteile-wms-a9a5c3b1) documents official locality boundaries. Loading boundary polygons is outside this plan.

## Execution Results

- Implemented locality-only validation, parsing, matching, SQL persistence, dialogue choices, localized summaries and acceptance reasons. The current uncommitted translation and notification work was preserved.
- Renamed `internal/domain/district.go` and its test to `locality.go` / `locality_test.go`. Added `migrations/00017_use_listing_localities.sql`, its migration test, and `internal/repository/locality_pipeline_integration_test.go`.
- Added the fallback introduction to the scope because the model-error path also advertised districts. No new dependency or filter field was added.
- RED/GREEN runs covered district collapse, unsupported locality selections, old tool choices/labels, missing SQL locality data and acceptance explanations.
- `make check`, `go vet ./...`, `make build` and `make test-integration` passed. Integration used an isolated disposable PostgreSQL container and ran with the race detector. Three existing optional server/deployment tests were skipped because `SETUP_POSTGRES_CONTAINER` was not configured; those scripts were not changed.
- Built binary help/version entry points passed. The built migration CLI applied all 17 migrations to the disposable database.
- Independent review found no Critical or Important issues. Deferred minor: the version-cache test covers reload/fallback with explicit versions; it does not directly pin the real translation hash change. The existing hash implementation includes the changed English catalog.
- Live model interpretation, live Telegram behavior and production rollout were not exercised. Captured Telegram `sendMessage` requests cover exact-locality delivery and suppression locally.
- Changes remain uncommitted in the original feature checkout. No production database, shared branch or deployed service was changed.

## Production Deployment

- User authorized production rollout and migration 00017 on 2026-11-04.
- Release was cut from clean main at `047f297` in an isolated checkout; the original working tree and draft translation feature were preserved.
- [PR #10](https://github.com/imbpp123/ai-apartbot/pull/10) merged as `ea46da3707de22d260ae8fe15b8e09e0e084d7b5` after all CI jobs passed. Release: [v1.0.4](https://github.com/imbpp123/ai-apartbot/releases/tag/v1.0.4).
- [Release workflow](https://github.com/imbpp123/ai-apartbot/actions/runs/41859159722) passed checks, image publication and deployment. It stopped the previous process, applied up migrations and started the digest-pinned image.
- Read-only production verification confirmed `v1.0.4`, the expected commit/image, applied migration `17|t`, the `locality` column with no `district` column, one running application container, zero restarts and both Telegram readiness markers. Sentry received startup, source-reader and acceptance-source readiness records for `wohnzilla@v1.0.4`.
- Image digest: `sha256:c864fe8c38d4a103a471d281774fc2b8858423dff74509a6681d2dbbebb48278`.
- Production migrations are 00001–00015 and 00017. The unrelated local translation migration 00016 was not shipped. It must receive a new number above 17 before a future release; adding it below an already applied 17 would be out of order for Goose.
- The clean release migration test starts from 15 and lists the actual migration versions. The old acceptance-migration test was pinned to 15 so its Down call tests the intended migration. Clean release checks and PostgreSQL integration passed after that fix.
- Real stored source addresses contained Oberschöneweide, Kreuzberg, Hellersdorf, Marienfelde and Wilmersdorf, confirming that supported source messages can report exact localities.
- The current production active filter still contains unsupported composite district names. The user was informed that it must be replaced with locality choices and activated again; Sentry confirmed `active filter is invalid; matching skipped`. No saved filter preferences were changed during deployment.
- No live test messages were sent, and no separate live-model interpretation check was performed.
