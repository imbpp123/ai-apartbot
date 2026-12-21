# Plan: notification card

Spec: [SPEC-notification-layout.md](SPEC-notification-layout.md). One part =
one build thread = one PR, in this order.

## Depends on

Nothing has to be merged first. Two plans in progress touch the same code:

- inberlinwohnen Part 2 adds `domain.ListingSourceName(listing)` and makes
  `notification_text.go` call it for the source line (one line).
- Vonovia/DW Part 3 adds "Vonovia" and "Deutsche Wohnen" to
  `webSourceNames` in `domain/source_name.go`.

This plan does not change `source_name.go`. Part 1 rewrites
`notification_text.go`. Whichever PR merges second rebases: if
`ListingSourceName` is in `main`, Part 1 uses it; if not, Part 1 uses
`domain.SourceName(listing.Parser)` and inberlinwohnen Part 2 changes that one
call in the new code. The build thread checks `main` before it starts and says
in the PR which case it was.

## Assumptions

Decisions that the spec did not make. The build threads follow them unless the
user says otherwise.

- **Bold with message entities, not HTML.** The text stays plain. The sender
  adds one Telegram `bold` entity (`models.MessageEntity`, offset and length
  in UTF-16 units) for the card line. Reasons: source text (address, company)
  is never parsed, so `<`, `>`, `&`, `*` need no escaping and cannot break the
  send; the stored `notifications.text` stays plain; the length rules
  (`notificationUnits`, 4096) stay as they are, because entities do not count
  toward the text length.
- **Which line is bold.** The first line that starts with `🏠 `, up to its end
  (without the `\n`). The sender side finds it in the final text with one
  helper, `cardBold(text string) (offset, length int, ok bool)`, in
  `notification_text.go`. This works for both kinds without extra state: a
  listing notification starts with the card line; an acceptance report has a
  fixed Russian header first and the card after the empty line. No header,
  label or catalog text starts with `🏠`. Source text comes after the card
  line, so it cannot move the match. No match: no entity.
- **Where the entity is set.** `NotificationMessage` gets a field
  `Bold *TextSpan` (`TextSpan{Offset, Length int}`, UTF-16 units). The
  `Prepare` callback in `NotificationDelivery.ProcessOne` fills it from
  `fresh.Text` with `cardBold`. `Runtime.SendNotification` adds
  `Entities: []models.MessageEntity{{Type: models.MessageEntityTypeBold, ...}}`
  when `Bold` is set. Nothing else in the sender changes.
- **Catalog keys.** The keys `n0`…`n8` are removed. New keys (English / Russian
  / German built in):
  - `nRooms`: `rooms` / `комн.` / `Zi.`
  - `nArea`: `m²` / `м²` / `m²`
  - `nShort`: `short-term` / `на короткий срок` / `befristet`
  - `nPaywall`, `nExchange`: the texts of today's `n7`, `n8`, unchanged
  - `nSource`: `Source` / `Источник` / `Quelle`
  - `openListing`: `Listing` / `Объявление` / `Angebot` (changed)
  - `openMap`: `Map` / `Карта` / `Karte` (new; replaces the fixed
    "Google Maps")
  The emoji, `€`, `warm` and ` · ` are not in the catalog. `validateCatalog`
  checks `openMap` like `openListing` (at most 64 units). The English catalog
  changes, so `TranslationVersion()` changes and stored catalogs of other
  languages are translated again on the next use; until then English is used
  (existing behaviour, no code change).
- **Built-in labels in one place.** `notificationLabelsFor` and the language
  switch in `notificationLinks` go away; both read `builtInCatalog(language)`
  when no catalog is passed. One source of truth for ru/de/en.
- **Card line format.** `🏠 <rooms> <nRooms>`, then ` · <area> <nArea>` when
  `Area != nil`, then ` · €<price>`, then ` warm` when the source line is
  shown, then ` · <nShort>` when `RentalPeriod == "short"`. Rooms as today
  (`strconv.FormatFloat(rooms, 'f', -1, 64)`). Area: `math.Round`, printed as
  an integer (`34.6` → `35`).
- **"warm" rule.** `warm` is shown exactly when the listing has a source name
  (the same function that gives the source line returns non-empty). This
  covers inberlinwohnen too (its parser name is not in `webSourceNames`, but
  `ListingSourceName` returns a name). Telegram listings: no `warm`, no source
  line.
- **Address line and cutting.** The address line is always written, also
  when the address is empty, so `compactNotificationLimit` can still measure
  the text without the address and cut only the address with `…`. The card
  line and all labels are never cut.
- **Acceptance report.** Keeps its Russian header, then an empty line, then
  the new card in Russian (built-in catalog). It gets the bold entity through
  the same `cardBold` rule. Its buttons use the new labels too.
- **Matching snapshot.** `MatchingProcessor` keeps storing
  `formatNotification(...)` as the first text. Delivery rebuilds the text at
  send time, as today, so old pending notifications get the new card when
  they are sent. Already sent messages do not change.

## Part 1: Card text, catalog and buttons

Tasks:
- Rewrite `formatNotification` in `internal/service/notification_text.go` to
  the spec layout: card line, `📍` localities (joined with `, `, left out
  when empty), address, `⚠️` paywall, `⚠️` exchange, then an empty line and
  `🏢 <nSource>: <name>` when there is a source name.
- New catalog keys in `builtInCatalog` (`translation_text.go`), remove
  `n0`…`n8`, `openMap` check in `validateCatalog`.
- `notificationLinks`: labels `🔗 <openListing>` and `🗺 <openMap>`; same URLs
  and the same rules for when the map button is shown.
- Remove `notificationLabelsFor` and the language switch in
  `notificationLinks`.
- Update the tests that use the old keys (`translations_test.go`,
  `translation_test.go` in `adapters/openai`,
  `translation_pipeline_integration_test.go`).
- `docs/usage.md`, section "Notifications": describe the new card in a few
  lines.

Tests:
- Russian web listing with area and one locality gives exactly the spec
  example text (without bold).
- German and English: same lines with their labels.
- Telegram listing: no `warm`, no empty line, no source line.
- No area: no area part. Area `34.6` → `35`.
- No localities: no `📍` line. Two localities: joined with `, `.
- Short-term: ` · на короткий срок` at the end of the card line; long-term
  shows nothing.
- Paywall and exchange lines with `⚠️`, in spec order, before the source
  block.
- Long address: only the address is cut with `…`, the text fits 4096 units,
  the card line is unchanged. Too long without the address:
  `message_too_long` as today.
- Catalog: all keys present; a translated catalog without `openMap`, or with
  `openMap` over 64 units, is rejected; the English catalog change changes
  `TranslationVersion()`.
- Buttons: labels with emoji in ru/de/en and from a translated catalog; no map
  button without an address or when the map URL is over 2048 bytes.
- Acceptance report body uses the new card.

Done when:
- [ ] `make check` passes.
- [ ] The spec example is a test and passes.
- [ ] `docs/usage.md` describes the new card.

## Part 2: Bold card line

Tasks:
- `TextSpan` and `NotificationMessage.Bold` in `notification_text.go`;
  `cardBold(text)` helper.
- `NotificationDelivery.ProcessOne`: fill `Bold` from `fresh.Text`.
- `telegrambot.Runtime.SendNotification`: send one bold entity when `Bold` is
  set.

Tests:
- `cardBold`: listing text → offset 0, length = UTF-16 units of the card line
  (the `🏠` counts 2); acceptance text → offset after the header and the empty
  line; text without `🏠 ` → no span; an address that contains `🏠 ` after
  the card line does not change the result.
- Delivery: the message passed to the sender has the span for a listing and
  for an acceptance report.
- Sender: with `Bold`, `SendMessageParams.Entities` has one bold entity with
  that offset and length and `ParseMode` is empty; without `Bold`, no
  entities.
- An address with `<b>&*_` is sent as plain text (no parse mode), and the
  entity still covers only the card line.

Done when:
- [ ] `make check` passes.
- [ ] Local run on Nikolai's computer (`make run` with a test database and a
      test user, as in the source plans): a matching listing arrives with a
      bold first line, the `📍` and `🏢 Источник:` lines and the buttons
      `🔗 Объявление` / `🗺 Карта`. The PR gives the exact commands.

## Not in this plan

- Items under "Later" in the spec (WBS, available-from date, price per m²,
  warm/kalt for Telegram).
- Deploy (separate step after both parts are merged).
