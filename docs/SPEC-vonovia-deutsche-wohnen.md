# Vonovia and Deutsche Wohnen sources spec

## Goal
Add the Berlin rental offers of Vonovia and Deutsche Wohnen as two more
listing sources. Users get notifications about their flats through their
existing filters, the same way as for Stadt und Land.

This spec builds on the Stadt und Land spec (`docs/SPEC.md`) and its plan
(`docs/PLAN.md`): the shared web-source poller (`internal/websource`), the
`source_keys` table, the postal code fallback and the notification source line
come from there. This work adds only two source packages and two entries in
the web-source list.

## In scope (MVP)
- Two independent sources (Nikolai, 2026-12-21):
  - `vonovia`, display name "Vonovia".
  - `deutschewohnen`, display name "Deutsche Wohnen".
  Each has its own seen keys, its own enabled flag, its own poller goroutine
  and its own failure reports. One broken site does not stop the other.
- Both sites use the same API, so one shared HTTP client is allowed. It lives
  in its own package that both sources import. The sources never import each
  other.
- All Berlin flats (`immoType=wohnung`). Parking spaces, garages and
  commercial units are not read. User filters do the selection.
- Behavior as for Stadt und Land (Nikolai, 2026-12-21): poll every 5 minutes
  with jitter, process every key not in the database (the first run sends all
  current flats), the notification gets one line with the display name,
  locality from the address or the postal code.
- Price is the Warmmiete from the exposé page (Nikolai, 2026-12-21). The list
  API has only the Kaltmiete.

## Later
- WBS flag and "available from" date (the exposé page has both).
- Price changes and removed offers.
- Other cities.

## Data source
Checked on 2026-12-21 in a browser. The cloud container and the device shell
cannot reach either site; the server must be checked before deploy.

- Hosts: `https://www.vonovia.de` and `https://www.deutsche-wohnen.com`.
- Token: `GET /api/real-estate/search-token` (same path on both hosts) returns
  `{"token": "...", "ttl": 900}`. Each list request sends it in the header
  `X-VON-Search-Token`. Without it the list answers 406. A token lives 15
  minutes; the client gets a new one for every check.
- List:
  - Vonovia: `GET /api/real-estate/list`
  - Deutsche Wohnen: `GET /api/deuwo-real-estate/list` with `dataSet=deuwo`
  - Parameters: `rentType=miete&city=Berlin&immoType=wohnung&limit=50&offset=N`.
    `limit` above 50 answers 406. Unknown parameters answer 403.
  - Answer: `{"paging": {"info": {"count": total, "limit": 50}}, "results": [...]}`.
    Read pages until `count` offers are read.
- `immoType` values: `wohnung`, `gewerbe`, `parkplatz`, `haus`. Without it the
  list mixes in parking and commercial units, and commercial units have
  `anzahl_zimmer > 0`. So the client always sends `immoType=wohnung`.
- Fields used from one list item:
  - `wrk_id` (for example `1717640003`): external key.
  - `anzahl_zimmer` (integer), `groesse` (number, m²).
  - `strasse`, `plz`, `ort` (for example `Berlin OT Wilmersdorf`; sometimes a
    district such as `Berlin OT Charlottenburg-Wilmersdorf`, or only `Berlin`).
  - `slug`: part of the exposé URL.
  - `preis` is the Kaltmiete and is not used for the price.
- Exposé page (server-rendered HTML):
  - Vonovia: `https://www.vonovia.de/zuhause-finden/immobilien/<slug>`
  - Deutsche Wohnen: `https://www.deutsche-wohnen.com/mieten/mietangebote/<slug>`
  - The "Kosten" block has `Kaltmiete`, `Nebenkosten`, `Heizkosten` and
    `Warmmiete` (for example `Warmmiete 1.773,13 €`).
- On 2026-12-21: Vonovia had 15 flats in Berlin (77 offers of all types),
  Deutsche Wohnen had 61 flats (140 of all types).

## Behavior
- Listing fields:
  - Rental type: `long`.
  - Rooms: `anzahl_zimmer`.
  - Price: Warmmiete from the exposé page, rounded to whole euros.
  - Area: `groesse`.
  - Address: `<strasse>, <plz> Berlin`, plus `, <Ortsteil>` when `ort` is
    `Berlin OT <name>`.
  - URL: the exposé URL above.
  - External key: `wrk_id`.
- Locality: the shared rule. An Ortsteil from `ort` wins. A district name or
  plain `Berlin` gives no Ortsteil, so the postal code fallback decides.
- Warmmiete: the client opens the exposé page once for each key it has not
  read before in this process and keeps the result in memory. So the poller
  interface does not change. After a restart the client reads the pages of
  all current flats once more (about 80 pages), then only new ones.
- Payload: the raw list item plus the Warmmiete text from the exposé page, in
  one JSON object. The parser reads only the payload.
- New offer, repeat check, restart, one notification per user and offer: as
  for Stadt und Land.

## Errors and monitoring
- The list check fails as for Stadt und Land: network error or timeout, HTTP
  status not 2xx (also for the token), invalid JSON, or an empty page while
  `count` says there are more. The shared poller reports it to Sentry (first
  failure, then hourly) and backs off.
- An exposé page that cannot be read (network, status, no "Warmmiete" in the
  page): that flat is left out of this check and logged as a warning. It is
  not marked as seen, so the next check tries again. If a page fails in three
  checks in a row, it goes to Sentry once with the reason only.
- A flat with a missing or invalid field (rooms, area, address, key, slug,
  Warmmiete) is skipped by the parser, logged and sent to Sentry, as for
  Stadt und Land.
- No personal data in logs or Sentry (contact names are on the exposé page;
  the client does not store them).

## Edge cases
- Same `wrk_id` on two pages: kept once.
- `count` is 0: valid, nothing to do.
- Same flat on both sites: the keys are per source, so it could be sent twice.
  Unlikely: the exposé object IDs start with `82-` for Vonovia and `89-` for
  Deutsche Wohnen, so the two lists look disjoint. Accepted.
- Warmmiete with heating included (`Heizkosten enthalten: Ja`): the
  `Warmmiete` value is still used.
- Shutdown during a check, including during exposé reads: the check stops.

## Open questions
- Config names: `VONOVIA_ENABLED` and `DEUTSCHEWOHNEN_ENABLED`, default
  `true`, like `STADTUNDLAND_ENABLED`. Plan stage decides.
- Exposé reads: one at a time with a short pause (for example 1 second), so
  the first run makes about 80 page requests over a minute or two. Plan stage
  decides the exact pause.
- The server (oneapp) must reach both hosts. Check before deploy.
