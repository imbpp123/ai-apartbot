# Using Wohnzilla

Talk to `@wohnzilla_bot` in a private text chat. The first message registers the
user, sends an introduction and processes the same requirements. `/start` opens
or resumes the dialogue without deleting saved filters or history. Groups and
channels are ignored; attachments receive a text-only notice.

## Filters

Supported conditions are rental category (`long`: long-term unfurnished;
`short`: short-term furnished), rooms, monthly price in whole euros and Berlin
localities (Ortsteile), such as Prenzlauer Berg, Wedding or Friedenau. Whole
districts (Bezirke) are not selectable. Conditions are optional. Apartment area is not offered or matched;
old area values remain stored but inactive.

Say "2 rooms" for exactly 2, or "2.5 rooms" for exactly 2.5. For a range,
either bound is optional. "From 2 rooms" includes 2 and larger counts.
Ranges include the minimum and exclude the maximum. For example, `[2, 3)`
allows 2 and 2.5 and excludes 3. Equal or reversed bounds are invalid.
All selected conditions must match;
localities within one selection are alternatives. Missing listing data blocks a
match when that condition is required. Paywall and exchange offers are retained
with explicit warnings. An active empty filter accepts every valid listing;
a missing active filter is not a subscription.

Location names such as Pankow or Mitte mean the locality, not the whole district.
Existing saved names take this same meaning without expansion to other localities.
Old composite district selections, such as Friedrichshain-Kreuzberg, are invalid;
replace them with localities through the normal dialogue and confirm activation.
Invalid active filters do not produce matching notifications. Informal Kieze,
street-based areas and radius search are not supported.

Ask to activate, review the complete summary and send a separate confirmation.
Summaries and listing notifications use shared saved translations. Russian,
German and English are available without generation; another language is generated
on first filter preparation and reused across users and restarts. Missing or
failed translations use English. Supported tags contain a two/three-letter language
and optional two-to-eight-character script/region parts, such as `fr` or `pt-br`;
tags are normalized to lowercase and limited to 63 characters.
Use `да`/`нет`, `ja`/`nein` or `yes`/`no`; English yes/y/no/n work in every language.
For new languages the translated prompt explicitly offers `yes/no`.
The two notification buttons remain: the translated listing button and Google Maps.
Translation generation has a ten-second budget; errors can be retried during a
later preparation. Changing the translation version requires new generation for
languages without built-in texts. Rolling back the translation migration replaces
new-language filter selections with English.
Editing keeps the previous active filter until the changed filter is confirmed.
After restart or a failed reply, prepare a new activation summary. Model prose
cannot activate a filter without the application's confirmation check.

## Sources and matching

Configure source usernames through [environment settings](configuration.md).
The account reads only incoming regular messages sent within five minutes,
including its first connection. It polls every 15 seconds, never imports full
history, never marks messages read and never sends commands to source bots.
Messages that expire during processing or downtime are skipped.

BerlinFlatsBot uses a deterministic parser for supported ImmobilienScout24 and
Living in Berlin listing links. It keeps the reported rental period, rooms,
price, address and paywall/exchange flags without guessing warm/cold rent or
unknown localities. Area can be saved from a matching preview but is not used in
matching. Conflicting previews and unknown templates go to review; there is no
LLM fallback or property-page fetch. Recognized controls/welcome messages are
ignored. Other configured sources are collected without this parser.

The parser keeps an explicitly reported locality rather than its parent district.
An unmarked shared name, such as `Pankow, Berlin`, is ambiguous; a supported marker
such as `Pankow (Ortsteil)` or `Pankow (Pankow)` resolves it. Conflicting locality
names remain unknown. A locality-constrained filter does not match district-only
or ambiguous addresses. A filter without a location condition can still match them.

Matching uses active filters. Activation does not replay already processed
listings. Notifications are deduplicated by user and normalized listing URL.
Before delivery, age, current parse result, recipient and active filter are
checked again. Late changes cannot recall a Telegram request already in flight.

Listing notifications show rental period, rooms, price and address, plus any warnings.
The body has no heading or plain listing URL. The listing URL is available through
the `View listing` button (`Перейти` in Russian, `Zum Angebot` in German).
A separate `Google Maps` button opens the address.
The listing button follows the notification language. Maps searches the reported
address; an area-only address opens that area, not an exact building. The map
button is omitted when the address is blank or its encoded URL exceeds 2,048 characters.

Source history and its derived listings/results/notifications are retained for
one calendar month from send time. Users, filters, dialogue history and source
cursors survive that cleanup. Telegram source edits/deletions are not synchronized;
media files are not downloaded.

## Delivery and restart limits

Notifications are persistent and expire with the same five-minute source window.
Network/server failures retry after 2 then 10 seconds, with at most three attempts;
Telegram 429 also honors its retry delay and shared cooldown. `sent` means Telegram
acknowledged the message, not that the user read it. Lost acknowledgements or a
crash before saving success can cause duplicates; delivery is not exactly-once.
A blocked recipient is disabled until `/start`, preserving filters.

Dialogue turns are serialized per user and limited across users; replies share
sender limits with notifications. Queue overflow asks the user to resend. Pending
turns, duplicate tracking and activation permissions are in memory; accepted
history and filters are in PostgreSQL. Model errors do not undo already saved
messages/changes. Dialogue replies retry Telegram 429 up to three attempts, honoring
the retry delay; other send errors are not retried. Replies are plain text and
split to Telegram's message limit. [Configuration](configuration.md) defines request, queue and tool
limits; [architecture](architecture.md) describes persistence boundaries.

## Acceptance channel

Set the existing private channel invite in `TELEGRAM_ACCEPTANCE_CHAT`. The personal
account must be a member and must have started the bot. The application checks
membership without joining automatically; the bot does not need channel access.

Copy one fresh listing into that channel. Each post is a separate check, including
repeated URLs and the account's own posts. Edits and old history are not replayed.
Only the source account's active filter is checked. It receives a Russian
`Приёмочный тест` report with `matched`, `not_matched`, `insufficient_data`,
`parse_error` or `ignored` and a reason; a missing filter also produces a report.
Other subscribers do not receive acceptance posts. Reports use the normal
persistent delivery queue and expiry; the bot never writes to the channel.
Reports with a parsed listing include the same buttons, with Russian labels.
The acceptance channel cannot also be a normal configured source.
