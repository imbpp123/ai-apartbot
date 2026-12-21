# Stadt und Land source spec

## Goal
Add the apartment search of STADT UND LAND (a municipal housing company in
Berlin) as a second listing source. Users get notifications about its flats
through their existing filters, the same way as for `@BerlinFlatsBot`.

## In scope (MVP)
- A goroutine inside the bot process polls the Stadt und Land search every
  5 minutes, with about ±30 seconds of random jitter.
- It reads all offers, not only the ones with 4+ rooms. User filters do the
  selection (rooms, price, locality).
- Only flats (`immoType = wohnung`). Parking spaces and garages are skipped.
- Each offer that is not in the database yet goes through the normal
  pipeline: listing → matching → notifications.
- The list data is enough. The bot does not open detail pages.
- Sentry alerts when the site cannot be read (see Behavior).
- A postal code → Ortsteil table, built once from official open data, sets
  the listing locality. It is used for all sources, not only Stadt und Land.

## Later
- Exact locality from street and house number (Mietspiegel street directory).
- WBS warning and "available from" date. The detail page has them only as
  free text; the search API has a `wbs` filter that may help.
- Price changes and removed offers.

## Data source
- The page `https://www.stadtundland.de/wohnungssuche` loads its data in the
  browser from a public JSON API. No login, no HTML parsing:
  `POST https://d2396ha8oiavw0.cloudfront.net/sul-main/immoSearch`,
  body `{"offset": N}`, 10 offers per page. The answer is
  `{"data": [...], "count": total}`. Read pages until all `count` offers are read.
- Fields used from one offer:
  - `details.immoNumber` (for example `1050/8119/00207`): external ID.
  - `details.immoType`: only `wohnung`.
  - `details.rooms` (`"3.00"`), `details.livingSpace` (`"56.29"`).
  - `costs.totalRent` (German number format, for example `"1.725,35"`).
  - `address.street`, `address.house_number`, `address.postal_code`.
- On 2026-12-21 the API had 68 offers: 27 flats, 41 parking spaces and garages.

## Behavior
- Listing fields:
  - Rental type: `long` (Stadt und Land rents only long-term, unfurnished).
  - Rooms: `details.rooms`.
  - Price: `costs.totalRent` (Gesamtmiete), rounded to whole euros.
  - Area: `details.livingSpace`.
  - Address: `<street> <house number>, <postal code> Berlin`.
  - URL: `https://www.stadtundland.de/wohnungssuche/<immoNumber, URL-encoded>`,
    for example `.../wohnungssuche/1050%2F8119%2F00207`.
  - External ID: `immoNumber`.
- New offer: every check looks up each external ID in the database. An offer
  that is not there is saved and processed. An offer that is there is skipped.
  So the first run processes all current offers, and later runs only new ones.
  A restart or deploy does not send old offers again.
- Notification: the same layout as today (rental type, rooms, price, address,
  area, buttons "open listing" and "Google Maps") plus one line with the
  source name "Stadt und Land".
- Each offer goes to a user only once. A later price change or removal of the
  offer does nothing.
- Locality, for every source (Stadt und Land and `@BerlinFlatsBot`):
  - If the address names an Ortsteil (today's `LocalityFromAddress`), that
    Ortsteil wins.
  - Otherwise, if the address has a Berlin postal code, the bot looks it up in
    a generated table that maps each postal code to the Ortsteile that have
    addresses with this code. An Ortsteil with less than 1% of the code's
    addresses is left out (Nikolai, 2026-12-21): it is noise from a few
    border addresses.
  - One Ortsteil: the listing gets this locality.
  - Several Ortsteile (a listing can now have more than one locality): the listing matches a filter that contains any of them.
    A wrong extra notification is better than a missed flat.
  - Unknown code: no locality. The listing matches only filters without
    localities.
- Table source: the official "Adressen Berlin" open data set of Geoportal
  Berlin (address register with postal code and Ortsteil). A script builds
  the small table; the repo stores the script, the table and the source link
  with its license, not the large data file. Fallback source: the Mietspiegel
  street directory, which the bot already uses for Ortsteil names.
- Source data follows the existing retention: one month.

## Errors and monitoring
- A check fails when: network error or timeout, HTTP status not 2xx, invalid
  JSON, or a page without offers while `count` says there are more (API change).
- A failed check sends a Sentry event at the first failure of a series, then
  at most once per hour while the failures go on. Every failure is logged.
  The first good check after failures is logged as recovery.
- After a failed check, wait longer before the next try (backoff), but not
  longer than the normal 5-minute step plus jitter times a small factor.
- A flat with a missing or invalid field (rooms, price, address, ID) is
  skipped, logged and sent to Sentry. The other flats are processed.
- The Sentry event uses the existing allowlist: no personal data.

## Edge cases
- Same offer on two pages because the list moved during paging: processed once
  (unique external ID).
- `count` is 0: valid, nothing to do.
- An offer disappears and comes back with the same ID within the retention
  time: not sent again.
- Shutdown during a check: the check stops, the bot stops cleanly.

## Open questions
- Config: the MVP adds the source always on. Should there be an env variable
  to turn it off (for example `STADTUNDLAND_ENABLED`, default on)? Plan stage
  decides; default is yes.
- Five-minute freshness rule (AGENTS.md) applies to Telegram messages. For this
  source the "sent at" time is the time the bot first saw the offer.
