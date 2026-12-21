# Covivio source spec

## Goal
Add the Berlin rental flats of Covivio (a private housing company) as one more
listing source. Users get notifications about its flats through their
existing filters, the same way as for Stadt und Land.

This spec builds on the Stadt und Land work that is already merged: the shared
web-source poller (`internal/websource`), the `source_keys` table, the postal
code fallback and the notification source line. This work adds only one
source package and one entry in the web-source list.

## In scope (MVP)
- One source: key `covivio`, display name "Covivio".
- All Berlin flats. Commercial units (`gewerbe`), parking (`parken`) and other
  cities are not used. User filters do the selection.
- Behavior as for Stadt und Land (Nikolai, 2026-12-21): poll every 5 minutes
  with jitter, process every key not in the database (the first run sends all
  current flats), each flat goes to a user once, Sentry on failures, the
  notification gets one line "Covivio".
- Price is the Warmmiete from the list API. It is the same value as the
  Gesamtmiete on the exposé page (checked on one flat, 2026-12-21).
- The bot does not open exposé pages.
- All flats are sent, also flats only for seniors or only with WBS (Nikolai,
  2026-12-21). A WBS filter for all sources comes later.

## Later
- WBS and "seniors only" filter for all sources. For Covivio this information
  is only on the exposé page ("Wohnberechtigungsschein erforderlich" in
  "Preise und Kosten", and free text) and sometimes in the title. The payload
  keeps the whole list item, title included, so a later filter can use it.
- Price changes and removed offers.
- Other cities.

## Data source
Checked on 2026-12-21 in a browser. The cloud container and the device shell
cannot reach the site; the server must be checked before deploy.

- The page `https://www.covivio.immo/wohnen/immobilie-finden/` loads its data
  from a WordPress endpoint. No login, no token, no HTML parsing:
  `POST https://www.covivio.immo/wp/wp-admin/admin-ajax.php?action=search_object_list`
  with header `Content-Type: application/json` and body `{}`.
- One request returns all objects of all cities (108 on 2026-12-21). The
  answer has `pagination.max_num_pages = 0` and `posts = 108`: there are no
  pages.
- Answer: `{"success": true, "data": "<JSON text>"}`. `data` is a string that
  holds JSON again: `{"merkmale": {...}, "objects": [...], "pagination": {...}}`.
- The filter parameters of the page (`cities`, `objektart`) did not work in a
  direct call (a wrong value answers an HTML error text). The client sends `{}`
  and filters itself.
- Fields used from one object:
  - `id` (number, for example `2023879`): external key.
  - `objektart`: only `wohnung`.
  - `ort`: only `Berlin`.
  - `anzahl_zimmer` (text, for example `"2"` or `"1.5"`).
  - `wohnflaeche` (text, for example `"43.85"`).
  - `warmmiete` (German format, for example `"1.203,19"`).
  - `strasse`, `hausnummer`, `plz`.
  - `regionaler_zusatz`: Ortsteil, for example `Köpenick`; sometimes empty.
  - `url`: exposé link, for example
    `https://www.covivio.immo/objekt/berlin/kleine-senioren-wohnung-mit-balkon/`.
  - `kaltmiete`, `title`, `merkmale`, `images` are not used.
- On 2026-12-21 Berlin had 10 flats, 15 commercial units and 7 parking spaces.

## Behavior
- Listing fields:
  - Rental type: `long`.
  - Rooms: `anzahl_zimmer` (half rooms allowed, for example 1.5).
  - Price: `warmmiete`, rounded to whole euros.
  - Area: `wohnflaeche`.
  - Address: `<strasse> <hausnummer>, <plz> Berlin`, plus `, <Ortsteil>` when
    `regionaler_zusatz` is not empty.
  - URL: `url` from the API. Only `https://www.covivio.immo/` links are
    accepted.
  - External key: `id` as text.
- Locality: the shared rule. An Ortsteil named in the address wins (so a known
  `regionaler_zusatz` decides). An empty or unknown `regionaler_zusatz` gives
  no Ortsteil, so the postal code fallback decides.
- Payload: the raw JSON of the one object. The parser reads only the payload.
- New offer, repeat check, restart, one notification per user and offer: as
  for Stadt und Land.

## Errors and monitoring
- A check fails when: network error or timeout, HTTP status not 2xx, the body
  is not JSON, `success` is not `true`, `data` is not a JSON string with an
  `objects` list. The shared poller reports it to Sentry (first failure, then
  hourly) and backs off.
- An empty `objects` list is valid (nothing to do). The poller does not treat
  it as an error. Risk: if the site breaks this way, we see no alert. Accepted
  for the MVP, as for Stadt und Land with `count = 0`.
- A flat with a missing or invalid field (key, rooms, area, Warmmiete,
  address, URL) is skipped by the parser, logged and sent to Sentry with the
  reason code only, as for Stadt und Land.
- No personal data in logs or Sentry.

## Edge cases
- Same `id` twice in one answer: kept once.
- `warmmiete` is `"0,00"` or empty: invalid price, the flat is skipped.
- `anzahl_zimmer` is empty: invalid rooms, the flat is skipped.
- Same flat on another source: Covivio is not a municipal company, so it is
  not on inberlinwohnen.de. Cross-source duplicates are not expected.
- Shutdown during a check: the check stops.

## Open questions
- Config name: `COVIVIO_ENABLED`, default `true`, like `STADTUNDLAND_ENABLED`.
  Plan stage decides.
- The server (oneapp) must reach `www.covivio.immo`. Check before deploy.
