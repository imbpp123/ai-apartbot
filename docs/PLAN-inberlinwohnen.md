# Plan: inberlinwohnen.de source

Spec: [SPEC-inberlinwohnen.md](SPEC-inberlinwohnen.md). One part = one build
thread = one PR, in this order. The shared poller (`internal/websource`), the
`source_keys` table, the postal code fallback and the web-source list in `app`
are in `main` already (Stadt und Land work). This plan adds one source package,
one list entry and the company name in the notification line.

## Assumptions

Decisions that the spec did not make. The build threads follow them unless the
user says otherwise.

- **No poller change.** The short/full paging lives inside the client, not in
  the poller. The poller already handles a fetch that returns only part of the
  list: it marks only the returned keys as seen (`SaveOffers` updates
  `last_seen_at` for those keys), saves the unknown ones, and leaves other keys
  alone. `PruneKeys` deletes a key only after one month without being seen,
  and the hourly full check refreshes all keys, so a flat on page 4+ is never
  sent twice. Vonovia/DW and Covivio need no change here either.
- **Short or full check.** The client keeps the time of its last successful
  full check (`lastFull`, in memory). A check is full when `lastFull` is zero
  (first check after start) or at least one hour old; otherwise it reads only
  pages 1 to 3. `lastFull` is set only when a full check succeeds, so a failed
  full check is retried as full at the next check. One poller goroutine calls
  `Fetch`, so no lock is needed. After a restart the first check is full.
- **Payload is JSON.** `source_messages.payload` is `JSONB`, so the client
  cannot store the HTML. For each flat the client stores a small JSON object:
  `{"itemId": "25698", "details": {"Adresse": "...", "Zimmeranzahl": "1,0",
  ...}, "link": "https://..."}`. `details` holds all `dt`/`dd` pairs of the
  flat's `dl` as plain text (whitespace collapsed), so a later WBS feature can
  read `WBS` from saved data. The parser reads only this JSON.
- **HTML library.** `golang.org/x/net/html` (already an indirect dependency;
  it becomes direct). No regular expressions over HTML.
- **Page reading.** `GET https://www.inberlinwohnen.de/wohnungsfinder/?page=N`,
  N from 1. Timeout 30 s per request, body limit 10 MB, like Stadt und Land.
  The total comes from `Wir haben <n> Wohnungen` (German thousands dot
  allowed); pages = ceil(total / 10). A full check reads all pages (at most
  200, else `too_many_pages`), a short check reads `min(3, pages)`.
- **Pause between pages.** 1 second, also in a short check. A full check of
  51 pages takes about a minute. The pause stops when the context ends.
- **User-Agent.** `Wohnzilla (+https://github.com/imbpp123/ai-apartbot)`. The
  pre-deploy check uses the same value.
- **Check errors** (`domain.SourceError` reasons): `timeout`, `network`,
  `http_<code>`, `layout` (no total on the page, or the page has
  `apartment-` items but none can be read), `short_page` (a page without
  flats while the total says there are more), `too_many_pages`. Total 0 is a
  valid empty result.
- **Bad item.** An item without an `itemId` is skipped by the client and
  logged with `slog.Error` (reason `missing_id`), as in Stadt und Land. All
  other field checks are in the parser.
- **Parser rules.**
  - Rooms: `Zimmeranzahl`, German decimal. Price: `Gesamtmiete` without
    `€`, German number, rounded. Area: `Wohnfläche` without `m²`. Reuse the
    same number rules as Stadt und Land (copy the small `number` function;
    source packages do not import each other).
  - Address: `Adresse` is `<street and number>, <PLZ>, <Bezirk>`. The parser
    keeps `<street and number>, <PLZ> Berlin` and drops the Bezirk. This
    matters: `LocalitiesFromAddress` lets an Ortsteil named in the address
    win, and many Bezirk names are also Ortsteil names (Spandau, Pankow,
    Neukölln), which would give a wrong single locality.
  - URL: the `link`. If its host is `stadtundland.de` or
    `www.stadtundland.de`, it becomes
    `https://www.stadtundland.de/wohnungssuche/` + `url.PathEscape(<decoded
    last path part>)`, the exact form that the Stadt und Land parser writes.
    Other links stay as they are but must be `https`.
  - External ID: `itemId`. Rental period: `long`.
  - Error codes: `invalid_payload`, `missing_id`, `invalid_rooms`,
    `invalid_price`, `invalid_area`, `missing_address`, `invalid_link`,
    `invalid_listing`. Logged with `slog.Error` like Stadt und Land.
- **Company in the notification line.** `domain.SourceName(parser)` stays for
  the other sources. A new `domain.ListingSourceName(listing Listing) string`
  in `source_name.go` returns, for parser `inberlinwohnen`,
  `<company> (inberlinwohnen.de)` from the host of `listing.URL` (without
  `www.`), and `inberlinwohnen.de` for an unknown host; for every other parser
  it returns `SourceName(listing.Parser)`. `notification_text.go` calls the
  new function (one line). The host table: `berlinovo.de` → berlinovo,
  `degewo.de` → degewo, `gesobau.de` → GESOBAU, `gewobag.de` → Gewobag,
  `howoge.de` → HOWOGE, `stadtundland.de` → Stadt und Land, `wbm.de` → WBM.
  Part 1 checks these hosts against the fixture; a host that differs is fixed
  in the table, not guessed.
- **Collision.** Vonovia/DW Part 3 and Covivio also add entries to
  `webSourceNames` in `source_name.go` and to `web_sources.go` / `config.go`.
  These are small additive edits; the later PR rebases.
- **Config.** `INBERLINWOHNEN_ENABLED`, default `true`; any value other than
  `true` or `false` is a config error, like `STADTUNDLAND_ENABLED`.
- **Fixtures.** The cloud container and the device shell cannot reach the
  site. The build thread saves the page source of page 1 and of the last page
  from the built-in browser on Nikolai's computer, trims each to the total line
  and two or three flats (one Stadt und Land flat, one other company, one with
  a `1.xxx,xx` rent), and commits them to `internal/adapters/inberlinwohnen/
  testdata/`. Client tests serve them with `httptest`.

## Part 1: Client and parser

Tasks:
- Package `internal/adapters/inberlinwohnen` with `Name = "inberlinwohnen"`,
  `Client` (implements `websource.Fetcher`, imports only `domain`) and
  `Parser` (`service.ListingParser`, version `"1"`).
- Client: page reading, total, short/full choice with an injectable clock,
  pause with an injectable wait, item extraction (`div#apartment-<id>`, its
  `dl`, the `a[wire:click="processDeeplink"]` href), dedup of the same
  `itemId` across pages, errors as above, one `slog.Info` per check with
  `mode` (`short`/`full`), `pages` and `offers`.
- Parser: the rules above.
- Fixtures as above.

Tests:
- Client: first check is full and reads all pages; next check within an hour
  reads 3 pages; after one hour full again; a failed full check keeps the next
  check full; fewer than 3 pages in total; total 0; missing total → `layout`;
  items present but none readable → `layout`; empty page before the total →
  `short_page`; HTTP 503 → `http_503`; timeout; same `itemId` on two pages →
  once; item without id skipped; context cancel during the pause stops the
  check.
- Parser: fixture flats → expected listings; `2,5` rooms; `1.700,00 €`;
  missing or invalid rooms, price, area, address, link; Bezirk dropped from
  the address; Stadt und Land link `https://stadtundland.de/wohnungssuche/
  1001%2F5128%2F00145` gives the same URL as the Stadt und Land parser for
  immoNumber `1001/5128/00145` (test compares the strings); `http` link
  rejected.

Done when:
- [ ] `make check` passes.
- [ ] `architecture_test.go` passes: the package does not import `websource`
      or another source.
- [ ] A fixture flat with `Adresse = "Gartenfelder Straße 47A, 13599,
      Spandau"` gets address `Gartenfelder Straße 47A, 13599 Berlin` and its
      localities from postal code 13599 (unit test).
- [ ] The host table in the Assumptions matches the exposé hosts seen in the
      fixtures and in the browser on the day of the build (the PR lists them).

## Part 2: Notification line, wiring, config and docs

Tasks:
- `domain.ListingSourceName` and its host table; `notification_text.go`
  uses it.
- `app/web_sources.go`: entry `inberlinwohnen` with client, parser and
  enabled flag; register the parser.
- Config `INBERLINWOHNEN_ENABLED`.
- Docs: `docs/configuration.md` (variable), `docs/architecture.md` (short and
  full checks inside the client; partial fetch and seen keys),
  `docs/usage.md` (new source, line `<company> (inberlinwohnen.de)`, one
  notification when Stadt und Land and inberlinwohnen.de show the same flat).

Tests:
- `ListingSourceName`: each of the seven hosts, with and without `www.`;
  unknown host → `inberlinwohnen.de`; `stadtundland` parser →
  `Stadt und Land`; Telegram parser → empty.
- Notification text: inberlinwohnen listing from degewo ends with
  `degewo (inberlinwohnen.de)`; Stadt und Land and `@BerlinFlatsBot`
  texts unchanged.
- Config: default, `false`, invalid value.

Done when:
- [ ] `make check` and `make test-integration` pass.
- [ ] Integration test: a Stadt und Land flat saved by both sources (same
      URL) creates one notification per user.
- [ ] Local run with `make run` and a test database on Nikolai's computer:
      the log shows a full first check with about 50 pages, then short
      checks; a test user with a matching filter gets a notification with the
      company line. The PR gives the exact commands (the site is reachable
      only there).
- [ ] A restart does not send the same flats again.
- [ ] `INBERLINWOHNEN_ENABLED=false` starts the bot without this poller, and
      Stadt und Land still runs.

## Pre-deploy check (Nikolai, on oneapp, before the release)

The home page already returns 200 from oneapp. The bot reads the finder pages,
so check those, with the bot's User-Agent:

```sh
UA='Wohnzilla (+https://github.com/imbpp123/ai-apartbot)'
for p in 1 2; do
  curl -sS -A "$UA" -o /tmp/ibw-$p.html -w "page $p: %{http_code} %{time_total}s\n" \
    "https://www.inberlinwohnen.de/wohnungsfinder/?page=$p"
  grep -o 'Wir haben [0-9.]* Wohnungen' /tmp/ibw-$p.html | head -1
  grep -o 'id="apartment-[0-9]*"' /tmp/ibw-$p.html | sort -u | tr '\n' ' '; echo
done
rm -f /tmp/ibw-*.html
```

Good result: both pages `200`, the same total, 10 item ids each, and page 1
and page 2 show different items. A `403`, a challenge page or `0` items means
the server is blocked: do not enable the source (`INBERLINWOHNEN_ENABLED=false`)
and tell the coordinator.

## Not in this plan

- Deploy itself (separate step after the parts are merged).
- Items under "Later" in the spec (WBS, available-from date, price changes).
- Cross-source dedup beyond the existing unique `(user_id, url)`.
