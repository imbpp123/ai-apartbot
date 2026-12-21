# inberlinwohnen.de source spec

## Goal
Add the flat finder of inberlinwohnen.de as one more listing source. The site
lists the free flats of all seven municipal housing companies of Berlin
(berlinovo, degewo, GESOBAU, Gewobag, HOWOGE, STADT UND LAND, WBM). Users get
notifications about these flats through their existing filters, the same way
as for Stadt und Land.

This spec builds on the Stadt und Land spec (`docs/SPEC.md`) and its plan
(`docs/PLAN.md`): the shared web-source poller (`internal/websource`), the
`source_keys` table, the postal code fallback and the notification source line
come from there. This work adds one source package and one entry in the
web-source list.

## In scope (MVP)
- Source key `inberlinwohnen`, its own seen keys, enabled flag, poller
  goroutine and failure reports.
- All flats of all seven companies. User filters do the selection.
- Behavior as for Stadt und Land (Nikolai, 2026-12-21): poll every 5 minutes
  with jitter, process every key not in the database (the first run sends all
  current flats), price is the Gesamtmiete, locality from the address or the
  postal code.
- Paging (Nikolai, 2026-12-21): a normal check reads only the first 3 pages
  (the newest 30 flats). The first check after start and then one check per
  hour read all pages.
- Notification source line with the company and the site, for example
  `degewo (inberlinwohnen.de)` (Nikolai, 2026-12-21).
- Both sources stay on for Stadt und Land flats, and a user gets such a flat
  only once (Nikolai, 2026-12-21; see Behavior).

## Later
- WBS line in the notification and a WBS filter (Nikolai, 2026-12-21: later).
  The page has `WBS: erforderlich / nicht erforderlich`.
- "Available from" date (`Bezugsfertig ab`).
- Price changes and removed offers.

## Data source
Checked on 2026-12-21 in a browser. The cloud container and the device shell
cannot reach the site; the server must be checked before deploy.

- Page: `GET https://www.inberlinwohnen.de/wohnungsfinder/?page=N`.
  Server-rendered HTML (Laravel Livewire), no login, no JavaScript needed.
  10 flats per page, newest first by default. On 2026-12-21: 504 flats,
  51 pages. The page says the total: `Wir haben 504 Wohnungen für Sie
  gefunden`.
- One flat is a `div` with `id="apartment-<itemId>"`, for example
  `apartment-25698`. Inside it:
  - A `dl` with `dt`/`dd` pairs (German labels): `Adresse`
    (`Gartenfelder Straße 47A, 13599, Spandau`; the last part is the Bezirk,
    not the Ortsteil), `Zimmeranzahl` (`1,0`), `Wohnfläche` (`30,22 m²`),
    `Kaltmiete`, `Nebenkosten`, `Gesamtmiete` (`393,54 €`, `1.700,00 €`),
    `Bezugsfertig ab`, `Eingestellt am`, `WBS`, `Etage` and more.
  - The link "Alle Details" (`a[wire:click="processDeeplink"]`) to the
    exposé on the company site, for example
    `https://www.degewo.de/de/properties/W1100-22215-0023-0402.html` or
    `https://stadtundland.de/wohnungssuche/1001%2F5128%2F00145`.
  - A `wire:snapshot` JSON attribute on the title with `itemId`, `rooms`,
    `area`, `rentNet`, `street`, `number`, `zipCode`, `district`. It has no
    Gesamtmiete, so the `dl` is the main data.
- The company filter of the page uses an encrypted `q` parameter. The bot
  does not use it.

## Behavior
- Listing fields:
  - Rental type: `long`.
  - Rooms: `Zimmeranzahl` (German decimal, `2,5` → 2.5).
  - Price: `Gesamtmiete`, rounded to whole euros.
  - Area: `Wohnfläche`.
  - Address: `<street and number>, <postal code> Berlin` from `Adresse`.
  - URL: the exposé link of the company. A Stadt und Land link is written in
    the same form as the Stadt und Land source writes it
    (`https://www.stadtundland.de/wohnungssuche/<immoNumber, URL-encoded>`).
  - External key: `itemId`.
- Locality: the shared rule. The address names only the Bezirk, so in practice
  the postal code fallback decides.
- Same flat from Stadt und Land and inberlinwohnen.de: the two sources save
  it separately, but the URL is the same. Notifications are already unique
  per user and URL, so the user gets the flat once, from the source that saw
  it first. No new dedup code.
- Notification line: `<company> (inberlinwohnen.de)`. The company comes from
  the host of the exposé link: berlinovo, degewo, GESOBAU, Gewobag, HOWOGE,
  Stadt und Land, WBM. An unknown host gives `inberlinwohnen.de` alone.
- A short check (3 pages) reports only the flats it read. The poller saves
  the unknown ones; keys it did not see stay as they are. The hourly full
  check refreshes all keys.
- New offer, repeat check, restart, one notification per user and offer: as
  for Stadt und Land.

## Errors and monitoring
- A check fails on: network error or timeout, HTTP status not 2xx, a page
  without the total count, or a page without flats while the total says there
  are more. The shared poller reports it to Sentry (first failure, then
  hourly) and backs off.
- A flat with a missing or invalid field (rooms, Gesamtmiete, address, key,
  exposé link) is skipped by the parser, logged and sent to Sentry, as for
  Stadt und Land.
- If the page layout changes so that no flat can be read at all, the check
  fails (reason `layout`), so Sentry shows it.
- No personal data in logs or Sentry.

## Edge cases
- Same `itemId` on two pages (the list moved during paging): kept once.
- A new flat lands on page 4 or later during a short check (more than 30 new
  flats in 5 minutes, or a flat listed with an older date): the hourly full
  check finds it, so it can come up to one hour late.
- Total is 0: valid, nothing to do.
- Flats of the other six companies do not exist as separate sources today,
  so there is no other overlap.
- Shutdown during a check: the check stops.

## Open questions
- Config name: `INBERLINWOHNEN_ENABLED`, default `true`. Plan stage decides.
- Pause between page requests in a full check (for example 1 second, so a
  full check takes about a minute). Plan stage decides.
- The server (oneapp) must reach `www.inberlinwohnen.de`. Check before deploy.
