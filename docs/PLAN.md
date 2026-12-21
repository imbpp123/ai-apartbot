# Plan: Stadt und Land source

Spec: [SPEC.md](SPEC.md). One part = one build thread = one PR, in this order.
Parts 1 and 2 change locality for all sources. Parts 3 to 5 add the new source.

## Assumptions

Decisions that the spec did not make. The build threads follow them unless the
user says otherwise.

- **Storage reuses the source pipeline.** Each new offer is saved as a row in
  `source_messages` and then goes through the existing listing parser,
  matching and delivery. No second pipeline.
- **Source key.** Source name and `source` column: `stadtundland`. Account ID:
  `0` (no Telegram account). A migration allows `account_id = 0` in
  `source_messages` and `source_cursors`.
- **Offer identity.** A new table `source_keys` (`id`, `account_id`,
  `source`, `external_key`, `first_seen_at`, `last_seen_at`, unique
  `(account_id, source, external_key)`) remembers which `immoNumber` values the
  bot has seen. "Is the offer in the database" means a row in this table
  exists. Like a source cursor, it holds no offer data. `source_messages`
  gets a nullable `external_key` column for tracing. `message_id` stays a
  positive integer: the reader takes it from the source cursor of
  `stadtundland` (cursor + 1 for each new offer), so ordering and cursors work
  as today.
- **Sent at.** `sent_at` is the time when the bot first saw the offer. So the
  five-minute freshness rule works without changes.
- **Retention.** `source_messages` rows (payload, listing, parse result)
  are deleted after one month by the existing `PruneExpired`, as for Telegram.
  A key in `source_keys` stays while the offer is still in the API list, so an
  offer online for more than a month is not sent again. A key is deleted when
  its `last_seen_at` is older than one month.
- **Payload.** `text` is empty, `payload` is the raw JSON of the one offer.
  The parser reads only the payload.
- **Several localities.** `domain.Listing.Locality string` becomes
  `Localities []string`, and `listings.locality TEXT` becomes
  `listings.localities TEXT[]` (empty array = unknown). A listing matches a
  filter with locations when any of its localities is in the filter.
- **PLZ table in code.** The table is a generated Go file in `domain`
  (`postal_localities_gen.go`, a `map[string][]string`). `domain` stays free
  of I/O. The generator is a Go program in `tools/postalcodes/` that reads
  the downloaded data file and fails on any Ortsteil name that is not in
  `domain.Localities()`. The data file is not committed.
- **Notification source line.** The line is the plain source name
  "Stadt und Land", without a translated label, so the translation catalogs
  do not change. `@BerlinFlatsBot` notifications stay exactly as today.
  The name comes from the parser name in `listing_parse_results`; the listing
  table does not change for it.
- **Config.** `STADTUNDLAND_ENABLED`, default `true`. Any value other than
  `true` or `false` is a config error. No env variables for the interval or the
  API URL; they are constants.
- **Backoff.** After failures the wait doubles from 5 minutes up to 20 minutes
  (factor 4), plus jitter. One good check resets it.
- **Sentry.** The reader logs with `slog.Error` (goes to Sentry through the
  existing handler) at the first failure of a series, then at most once per
  hour. Other failures use `slog.Warn`. Fields: `source`, `reason` (short
  class such as `timeout`, `http_503`, `invalid_json`, `short_page`),
  `failures`. No URLs with IDs, no addresses.
- **Runner.** The Stadt und Land reader is a third runner in
  `Application.Run`. It returns only when the context ends. Its own check
  errors never stop the bot.
- **Parser version.** Parts 2 and 4 bump the parser versions, so pending
  messages are parsed again with the new rules.

## Part 1: Several localities per listing

Tasks:
- Migration: `listings.locality TEXT` → `listings.localities TEXT[] NOT NULL
  DEFAULT '{}'`. Copy a non-empty old value into a one-item array. Down
  migration keeps the first item.
- `domain.Listing.Localities []string`. `Validate` checks that each item is a
  known locality and that there are no duplicates.
- `domain.MatchListing`: with filter locations, no localities →
  `insufficient_data / unknown_locality`; no common locality → `not_matched /
  locality`; any common locality → continue.
- Repositories: listing save, matching read, notification delivery read use
  the array.
- `berlinflats` parser: `LocalityFromAddress` result goes into a one-item
  list (empty list when unknown). Behavior does not change.
- Tests: domain match cases (one, several, none, partly in filter),
  migration up and down, repository round trip.

Done when:
- [ ] `make check` passes, and `make test-integration` passes with a test
      database.
- [ ] A listing with `["Mitte", "Wedding"]` matches a filter with `Wedding`
      and does not match a filter with `Pankow` (unit test).
- [ ] `@BerlinFlatsBot` behavior is unchanged: existing parser and matching
      tests pass without edits to their expectations.

## Part 2: Postal code fallback for all sources

Tasks:
- `tools/postalcodes/`: a Go program that reads the "Adressen Berlin" data
  file (Geoportal Berlin, see Spec) and writes
  `internal/domain/postal_localities_gen.go`. The file header names the
  source link, the license and the data date. A `make postalcodes` target
  runs it. `docs/development.md` says how to refresh the table.
- If the data set cannot be downloaded or has no Ortsteil column, use the
  Mietspiegel street directory instead (fallback in Spec) and tell the user
  in the PR.
- `domain.LocalitiesFromAddress(address) []string`: an Ortsteil named in the
  address wins (today's `LocalityFromAddress`). Otherwise take the first
  five-digit Berlin postal code (10115–14199) from the address and look it up.
  Unknown code → empty list.
- `berlinflats` parser uses `LocalitiesFromAddress`. Bump its version.
- Tests: explicit Ortsteil wins over the code; code with one Ortsteil; code
  with several; unknown code; no code; generator rejects an unknown name.

Done when:
- [ ] `make check` passes.
- [ ] The generated table covers every Berlin postal code in the data set,
      and every name in it is in `domain.Localities()` (unit test over the
      whole table).
- [ ] `Kastanienallee 1, 10435 Berlin` gives `Prenzlauer Berg`, and an
      address with an Ortsteil and a postal code of another Ortsteil gives
      the named Ortsteil (unit tests).
- [ ] The repo has the script and the table, not the large data file.

## Part 3: Storage for web sources

Tasks:
- Migration: allow `account_id = 0` in `source_messages` and
  `source_cursors`; add `source_messages.external_key TEXT`; create
  `source_keys` (see Assumptions).
- `domain.SourceMessage.ExternalKey string`.
- Repository methods for the new reader (interface defined in the reader
  package):
  - `KnownKeys(ctx, accountID, source, keys) (map[string]bool, error)`.
  - `SaveOffers(ctx, accountID, source, messages, seenKeys, now)`: in one
    transaction, read the cursor, give each new message `cursor + i` as
    `message_id`, insert the messages and their keys with
    `ON CONFLICT DO NOTHING`, set `last_seen_at = now` for all `seenKeys`,
    save the new cursor.
  - `PruneKeys(ctx, accountID, source, now)`: delete keys with
    `last_seen_at` older than one month. Messages use the existing
    `PruneExpired`.
- Tests: integration tests for all methods, including a repeat save of the
  same key, a message pruned after a month while its key stays, and a key
  pruned after a month without sightings.

Done when:
- [ ] `make check` and `make test-integration` pass.
- [ ] Saving the same `immoNumber` twice gives one key and one message
      (integration test).
- [ ] An offer still online after its message was pruned is not saved again
      (integration test).
- [ ] Telegram source tests pass without changes.

## Part 4: Stadt und Land client and parser

Tasks:
- New package `internal/adapters/stadtundland`.
- Client: `POST https://d2396ha8oiavw0.cloudfront.net/sul-main/immoSearch`
  with `{"offset": N}`, read pages until `count` offers are read. Request
  timeout 30 seconds. A check fails on a network error, a non-2xx status,
  invalid JSON, or an empty page while `count` says there are more. The same
  `immoNumber` on two pages is kept once. Returns only `immoType = wohnung`,
  each with its raw JSON.
- Parser (`service.ListingParser`, name `stadtundland`): reads one offer from
  the payload and builds the listing as the Spec says: `long`, rooms, price
  from `costs.totalRent` (German number format, rounded), area, address
  `<street> <house number>, <postal code> Berlin`, URL with the URL-encoded
  `immoNumber`, external ID, localities from `LocalitiesFromAddress`.
  A missing or invalid field returns a `ListingParseError`.
- Test fixtures: a recorded API answer with flats and parking spaces, stored
  in `testdata/`. The cloud container and the device shell cannot reach the
  API; record it in the built-in browser. Remove personal data if any.
- Tests with `httptest`: paging, `count = 0`, duplicate across pages, each
  failure kind, context cancel. Parser: German numbers (`"1.725,35"`,
  `"980,00"`), missing fields, URL encoding.

Done when:
- [ ] `make check` passes.
- [ ] The recorded fixture parses into the expected listings, and parking
      spaces are skipped (unit test).
- [ ] Every failure kind from the Spec returns an error with its reason class
      (unit tests).
- [ ] `architecture_test.go` accepts the new package.

## Part 5: Polling, wiring, monitoring and notification line

Tasks:
- Reader in `internal/adapters/stadtundland`: every 5 minutes ± 30 seconds:
  fetch all flats, prune old messages and keys, save the offers whose key
  is not known and update `last_seen_at` of all current keys, then call the source pipeline (`Process(ctx, "stadtundland", 0,
  "stadtundland")`). Failure series, hourly Sentry, recovery log and backoff
  as in Assumptions. Stops cleanly when the context ends, also during a
  check.
- A flat that the parser rejects is logged and sent to Sentry with the reason
  code only (existing `review` path plus `slog.Error`).
- `app`: `STADTUNDLAND_ENABLED` config; register the parser in the parser map;
  add the reader as a runner.
- Notification: one extra line "Stadt und Land" for listings parsed by
  `stadtundland`.
- Docs: `docs/configuration.md` (new variable), `docs/architecture.md`
  (new source and package), `docs/usage.md` (what users see).
- Tests: reader with fake client and store (first run saves all, second run
  saves only new ones, failure series sends one error then one per hour,
  backoff limit, recovery), config parsing, notification text with and
  without the source line.

Done when:
- [ ] `make check` and `make test-integration` pass.
- [ ] Local run with `make run` and a test database: the log shows the first
      check, the flats are saved, and a test user with a matching filter gets
      a notification with the "Stadt und Land" line. The user runs this on
      their machine; the PR gives the exact commands.
- [ ] A restart does not send the same offers again (local run or
      integration test).
- [ ] `STADTUNDLAND_ENABLED=false` starts the bot without the reader.

## Not in this plan

- Deploy to the server: a separate step after the parts are merged.
- Items under "Later" in the Spec.
