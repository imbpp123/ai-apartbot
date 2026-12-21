# Plan: Vonovia and Deutsche Wohnen sources

Spec: [SPEC-vonovia-deutsche-wohnen.md](SPEC-vonovia-deutsche-wohnen.md).
One part = one build thread = one PR, in this order.

## Depends on

This plan builds on the Stadt und Land plan ([PLAN.md](PLAN.md)). Its parts
must be merged first:

- Part 2 (postal code fallback, `domain.LocalitiesFromAddress`): needed by the
  parsers here (Part 3).
- Part 3 (`source_keys`, `SaveOffers` with `seenKeys`) and Part 4 (shared
  poller `internal/websource`, `domain.WebOffer`, the adapter import rule in
  `architecture_test.go`): needed by Part 1 here.
- Part 5 (web source list in `app`, notification source line, the
  `*_ENABLED` config pattern): needed by Part 4 here.

Parts 2 and 3 here only need `domain` and can start once Stadt und Land
Part 4 is merged. Part 1 here is small: if Stadt und Land Part 4 is still
open when this plan is approved, its build thread can take Part 1 into the
same PR instead.

## Assumptions

Decisions that the spec did not make. The build threads follow them unless the
user says otherwise.

- **Seen-only offers (fix for the deferred Codex note).** Problem: when the
  exposé page of a flat that is already in `source_keys` keeps failing (for
  example after a restart, when the in-memory Warmmiete cache is empty), the
  client leaves the flat out of `Fetch`. The poller then does not refresh its
  `last_seen_at`. After one month `PruneKeys` deletes the key. When the page
  works again, the flat looks new and is sent a second time.
  Fix: a `domain.WebOffer` with an empty `Payload` means "still listed, no
  data this time". The poller uses such offers only for `seenKeys` (refresh
  `last_seen_at` of a key that exists) and never saves them as messages or
  new keys. So:
  - Known key, page fails: `last_seen_at` is refreshed, nothing is sent, the
    key is never pruned while the flat is listed.
  - Unknown key, page fails: nothing is saved, the next check tries again
    (as the spec says).
  This is a small, generic change in `internal/websource`; Stadt und Land
  always sends a payload and does not change.
- **Shared client package.** `internal/adapters/vonoviaapi` holds the API
  client for both sites. It imports only `domain`. The source packages
  `internal/adapters/vonovia` and `internal/adapters/deutschewohnen` import
  `domain` and `vonoviaapi`, never each other and never `websource`.
  `architecture_test.go` gets one named exception: adapter packages may
  import `vonoviaapi`, and `vonoviaapi` itself may import only `domain`.
- **One client per site.** Each source has its own `vonoviaapi.Client`
  (own host, list path, extra parameters, exposé URL prefix, Warmmiete cache
  and failure counters). They may share one `*http.Client`. So one broken
  site never blocks or changes the other.
- **Payload.** JSON object `{"item": <raw list item>, "warmmiete": "<text>"}`,
  where `warmmiete` is the text from the exposé page, for example
  `"1.773,13"`. The parser reads only the payload.
- **Warmmiete extraction.** Remove HTML tags, join whitespace, then take the
  first number after the word `Warmmiete` that is followed by `€`
  (German format, `1.773,13`). No match is a page failure with reason
  `no_warmmiete`. No new dependency.
- **Warmmiete cache.** In memory, per client: `wrk_id → warmmiete text`.
  After each fetch, entries whose key is not in the current list are dropped,
  so the map does not grow.
- **Exposé reads.** Only for keys not in the cache. One at a time, with a
  1 second pause between reads (constant). With the 30 second request
  timeout, a first run of about 80 pages takes about 1.5 minutes. The pause
  and every read stop when the context ends.
- **Exposé failure reports.** Per key, in client memory: a failure counter.
  Each failure logs `slog.Warn` with `source` and `reason` (`timeout`,
  `http_<code>`, `no_warmmiete`, `network`). At the third failure in a row it
  logs `slog.Error` once (goes to Sentry), with the same fields only: no
  slug, no URL, no address. A success resets the counter. Counters of keys
  that leave the list are dropped with the cache entry.
- **List failures.** Token or list errors fail the whole `Fetch` with a
  `domain` reason error (`timeout`, `http_<code>`, `invalid_json`,
  `short_page`), as for Stadt und Land. The poller does the Sentry reports
  and backoff. A new token is fetched at the start of each `Fetch`.
- **Request timeout.** 30 seconds for token, list page and exposé page.
- **Config.** `VONOVIA_ENABLED` and `DEUTSCHEWOHNEN_ENABLED`, default `true`.
  Any value other than `true` or `false` is a config error. Host names,
  paths, interval and pause are constants.
- **Parser names and versions.** Parser names are the source keys `vonovia`
  and `deutschewohnen`, version `1`.

## Part 1: Seen-only offers in the shared poller

Tasks:
- `domain.WebOffer`: document that an empty `Payload` means a seen-only
  offer.
- `internal/websource` poller: put every fetched key into `seenKeys`; build
  new messages only from offers with a payload and an unknown key. A key
  that comes twice in one fetch, once with and once without payload, is
  kept with the payload.
- Tests with the fake store: a seen-only offer with a known key refreshes
  `last_seen_at` and saves nothing; a seen-only offer with an unknown key
  saves nothing and no key; the same key with a payload in the next check is
  saved then.
- Integration test (repository): a key refreshed only by seen-only offers for
  more than a month is not pruned.

Done when:
- [ ] `make check` and `make test-integration` pass.
- [ ] Stadt und Land and Telegram tests pass without changes.
- [ ] The double-send case from Assumptions is covered by a test that fails
      without the change.

## Part 2: Shared Vonovia API client

Tasks:
- New package `internal/adapters/vonoviaapi` (imports only `domain`).
- `Site` config struct: host, list path, extra list parameters
  (`dataSet=deuwo` for Deutsche Wohnen), exposé URL prefix, source key (for
  logs). Two exported values `Vonovia` and `DeutscheWohnen` with the values
  from the Spec.
- `Client` with `Fetch(ctx) ([]domain.WebOffer, error)`:
  - Token request, then list pages with
    `rentType=miete&city=Berlin&immoType=wohnung&limit=50&offset=N` and the
    `X-VON-Search-Token` header, until `count` items are read.
  - Duplicate `wrk_id` across pages kept once.
  - For each key: cached Warmmiete, or read the exposé page (pause, timeout,
    failure counter as in Assumptions). Success: offer with payload.
    Failure: seen-only offer (empty payload).
  - Drop cache entries and counters of keys that are no longer listed.
- `ExposeURL(site, slug)` helper for the parsers.
- `architecture_test.go`: the `vonoviaapi` exception from Assumptions.
- Fixtures in `testdata/`: one recorded list answer per site (with paging if
  possible) and two exposé pages (one with `Heizkosten enthalten: Ja`).
  The cloud container and the device shell cannot reach the sites; record
  them in the built-in browser. Remove contact names, phone numbers and
  e-mails from the exposé pages before commit.
- Tests with `httptest`: token missing or non-2xx, list non-2xx, invalid
  JSON, short page, `count = 0`, two pages, duplicate across pages, request
  parameters and header (also `dataSet=deuwo`), exposé success, exposé
  failure kinds, third failure logs one error, cache hit makes no request,
  cache pruning, context cancel during the pause.

Done when:
- [ ] `make check` passes, without network.
- [ ] The recorded fixtures give the expected keys and Warmmiete texts
      (unit test).
- [ ] A failing exposé page gives a seen-only offer, and the third failure in
      a row logs exactly one `slog.Error` without slug or URL (unit test).
- [ ] A second `Fetch` with the same list makes no exposé requests (unit
      test).

## Part 3: Vonovia and Deutsche Wohnen sources

Tasks:
- `internal/adapters/vonovia` and `internal/adapters/deutschewohnen`
  (import `domain` and `vonoviaapi` only). Each has:
  - `NewClient(httpClient)`: a `vonoviaapi.Client` for its site.
  - `Parser` (`service.ListingParser`, name = source key, version `1`):
    reads the payload and builds the listing as the Spec says: `long`,
    rooms from `anzahl_zimmer`, price from `warmmiete` (German number,
    rounded to whole euros), area from `groesse`, address
    `<strasse>, <plz> Berlin` plus `, <Ortsteil>` for `Berlin OT <name>`,
    URL from `vonoviaapi.ExposeURL`, external ID `wrk_id`, localities from
    `domain.LocalitiesFromAddress`. A missing or invalid field returns a
    `ListingParseError`.
- If both parsers are the same except the site, the shared parse logic lives
  in `vonoviaapi` and each source package only sets its name and site.
- Tests: fixture items parse to the expected listings; `ort` as
  `Berlin OT Wilmersdorf`, as a district and as `Berlin`; German numbers
  (`"1.773,13"`, `"980,00"`); each missing or invalid field; URL per site.

Done when:
- [ ] `make check` passes.
- [ ] An item with `ort = "Berlin OT Wilmersdorf"` gets `Wilmersdorf`; an
      item with `ort = "Berlin"` gets its locality from the postal code
      (unit tests).
- [ ] `architecture_test.go` passes: the two source packages do not import
      each other or `websource`.

## Part 4: Wiring, config and docs

Tasks:
- `app`: two entries in the web source list: `vonovia` / "Vonovia" and
  `deutschewohnen` / "Deutsche Wohnen", each with its client, parser and
  enabled flag; register both parsers.
- Config: `VONOVIA_ENABLED`, `DEUTSCHEWOHNEN_ENABLED`.
- Docs: `docs/configuration.md` (two variables), `docs/architecture.md`
  (the shared client and the seen-only rule), `docs/usage.md` (two new
  sources).

Done when:
- [ ] `make check` and `make test-integration` pass.
- [ ] Config tests: defaults, `false`, invalid value.
- [ ] Local run with `make run` and a test database: the log shows the first
      check for both sources, flats are saved, and a test user with a
      matching filter gets a notification with the "Vonovia" or
      "Deutsche Wohnen" line. The user runs this on their machine (the
      sites are reachable only there); the PR gives the exact commands.
- [ ] A restart does not send the same flats again.
- [ ] `VONOVIA_ENABLED=false` starts the bot without the Vonovia poller, and
      Deutsche Wohnen still runs.

## Not in this plan

- Deploy, including the check that the server reaches both hosts: a separate
  step after the parts are merged.
- Items under "Later" in the Spec.
- Merging the same flat from two sources.
