# Architecture

## Package boundaries

| Package | Responsibility |
| --- | --- |
| `cmd/apartbot` | CLI, logging setup and shutdown signals |
| `cmd/migrate` | Standalone migration CLI |
| `migrations` | Embedded SQL and Goose provider |
| `internal/app` | Configuration, PostgreSQL pool, dependency assembly and client lifecycle |
| `internal/domain` | Entities, raw source messages, validation, typed filter changes and pure matching |
| `internal/service` | Registration, filters, dialogue, listing parsing and matching |
| `internal/repository` | PostgreSQL repositories using pgx and direct SQL |
| `internal/adapters/berlinflats` | Deterministic BerlinFlatsBot message parsing |
| `internal/adapters/openai` | Responses API mapping, tool schemas and prompt |
| `internal/adapters/telegrambot` | Polling, per-user queues and reply delivery |
| `internal/adapters/telegramaccount` | Personal account, source resolution, history polling and message mapping |

Services depend on domain and own the interfaces they consume. Adapters implement
those interfaces; only app assembles concrete components. Domain and service allow
no external dependencies except `google/uuid`; domain does not parse JSON.
[Architecture tests](../internal/architecture_test.go) enforce production imports.
Tests live beside the code they cover.

## Telegram clients

One application starts the bot transport and personal-account client concurrently,
with one shared cancellation context. A failure or unexpected exit of either
client stops the other; shutdown waits for both before closing PostgreSQL.
There is no separate source binary or account subcommand.

The bot owns user dialogues and outgoing bot replies. The personal account uses
MTProto through gotd/td and persists its authorization in a private local file.
The first startup signs in interactively; later startups reuse the session.
The adapter rejects bot accounts and does not create new Telegram accounts.
Session data, phone numbers, login codes and passwords are not logged.

The personal client polls the history of configured source usernames. It does not
use a live update subscription. Each resolved source has an independent reader,
identified by peer kind and numeric ID. Aliases that resolve to the same peer run
one reader. Source workers share the MTProto client and PostgreSQL pool; their
cursors and messages are separate. All readers stop with the account context.
A source read or storage failure retries; it does not stop other source readers.

The account adapter owns the small `SourceStore` interface. The PostgreSQL
repository implements it; app assembles both. `domain.SourceMessage` carries text,
its UUID, time, account ID, source key, external message ID and opaque JSON bytes. Domain does not
parse Telegram objects or JSON. Adding another supported chat needs configuration,
not a new reader or repository.

Messages and cursors have UUID primary keys. Unique constraints on account ID,
source key and external message ID prevent duplicates; Telegram message IDs alone
are not global. Raw incoming messages go to `source_messages`, separate from user
dialogue history. Imports read IDs after the saved cursor and accept only messages sent within the
last five minutes, including a first connection with no cursor. Outgoing messages and service events are skipped, but their
IDs can advance the cursor. Inserts are idempotent. The reader stops pagination at stale history. The cursor advances after recent
pages are saved, including IDs skipped for age; partial writes repeat safely
after failures or restarts. A stored
cursor never moves backwards. There is no atomic transaction for a complete
source sync, and downstream code must not use receipt order as message order.
Source edits, source deletions, media downloads and notification delivery are not implemented. Account messages never enter the user dialogue handler.

Each source sync also applies one-calendar-month retention by send time.
`SourceStore.PruneExpired` removes only that account and source's expired rows.
Foreign keys cascade deletion to listings, parse results and notifications. Retention preserves
source cursors, users, filters and dialogue messages. It is independent of the
five-minute processing window: month-old history is kept for inspection, but not
queued for parsing.

## Listing parsing

Each source reader keeps its configured username and calls a shared
pipeline of `service.ListingProcessor` and `service.MatchingProcessor` after collection, including when collection fails and
stored messages can still be processed. Service owns the `ListingParser` and
`ListingStore` interfaces. App registers source-specific parsers and connects the
PostgreSQL store. The account adapter knows only a small `SourceProcessor` port.
Adding another parser needs its own adapter and a registry entry in app.

The processor selects a parser by normalized source username. Unknown sources
remain raw. It reads pending messages in batches, scoped by account and source,
excluding messages outside the five-minute freshness window. The service checks send time again before each parse and skips messages that
expired after loading. It never passes source messages into user dialogue.
A parser returns a validated listing, `ErrNotListing` for a recognized source
service message, or a typed error for manual review. Only known service templates
are ignored; unknown texts stay visible for review.
Listings carry fractional room counts independently of integer filter bounds.
The `exchange_required` flag preserves the meaning of `Tauschwohnung`.
No missing area or district is guessed. The BerlinFlatsBot adapter accepts
validated ImmobilienScout24 and Living in Berlin listing URLs. A matching preview
with a different room count produces `conflicting_rooms`; neither value is treated
as authoritative. Previews belonging to another listing or provider are ignored.

`Listing` and `ListingParseResult` have UUID identities and a unique foreign key
to `SourceMessage`. The service generates UUID v4 IDs for new listing and result candidates before
saving them. ID generation failures leave the message pending. The repository
requires nonzero IDs and never generates them. One SQL statement atomically writes
the listing and parse result. Upserts preserve both stored IDs. Parse errors persist status `review`, a stable
reason code and a safe explanation; the original message stays unchanged. Review
logs contain the message UUID and code, not message text. Storage failures remain
pending and retry later. One malformed message does not block later messages. Known non-listing messages
are saved with status `ignored`, a reason code and no listing or warning. A parser
version change also rechecks fresh ignored messages.

A saved parser name and version prevent repeated parsing. A version change or
explicit status `pending` requeues a message only while it is still fresh. Reprocessing updates derived
fields without replacing UUIDs. If a newer parse fails, a previous listing can
remain for audit, but its result is `review`; future matching must require the
current result status `parsed`. Matching uses only the current `parsed` result; notification delivery is not implemented.

## Listing matching and notifications

`domain.MatchListing` is a pure function returning `matched`, `not_matched` or
`insufficient_data` with a reason code. All configured conditions are combined
with AND; selected districts are combined with OR. Numeric ranges include the
minimum and exclude the maximum. Missing optional listing data blocks a match
only when the filter restricts that field. A known mismatch has priority over
missing data. Invalid legacy filters are skipped and logged by ID without
changing stored conditions. Empty active filters are subscriptions with no
restrictions; missing active filters are not subscriptions.

The parser maps complete comma-separated locality or district address parts to a
canonical district. The local dictionary follows the [Berlin Mietspiegel district
and locality directory, page 2](https://www.berlin.de/sen/wohnen/_assets/service/strassenverzeichnis2023_pdf.pdf#page=2).
It recognizes all 97 localities, case differences, a `Berlin-` prefix and the
`(Ortsteil)` suffix. It does not match substrings of street names. Conflicting
recognized districts leave the field empty. The original address is preserved.
No geocoder, external page request or model call is used.

Service owns the `MatchingStore` interface. Its `MatchBatch` callback lets the
service prepare notifications inside the repository transaction without exposing
PostgreSQL to service. App connects the source pipeline, which attempts matching
even when parsing reports a storage failure. Both errors remain available to the
caller, and later source cycles retry unfinished work.

The PostgreSQL matching repository uses a repeatable-read transaction. It locks
up to 100 fresh unmatched listings and their current parse results with
`FOR UPDATE SKIP LOCKED`. Active filters and recipient rows are read in UUID
order, in pages of 100, with shared row locks. Filter updates wait until commit;
a concurrent update before its row is locked causes a serialization failure and
retry, so stale filter conditions cannot silently commit. Filters inserted after
the batch snapshot are used by later batches. No process-wide filter cache exists.

The service rechecks freshness for each candidate and generates notification
UUIDs in application code. Each notification contains a detached filter snapshot,
its stored ID and confirmation language, recipient, normalized listing URL,
complete plain-text body, `pending` status and creation/expiry times. The repository
also checks expiry with the database clock before insertion. Expiry is the source
send time plus five minutes. New rows have no database UUID default.

Notifications and each listing's `matched_parse_at` marker commit together,
including batches without recipients or matches. The marker identifies the parse
result's `processed_at` value; a later parse can requeue a still-fresh listing.
Unique `(user_id, url)` prevents duplicate notifications across messages and
reprocessing while the retained row exists. Existing notification text, snapshot
and UUID are preserved. Storage, ID or callback failures roll back the entire batch.

`Notification` is separate from dialogue `Message`; matching does not modify chat
history or call the Telegram sender. A future delivery worker must recheck expiry,
current parse status and active conditions, since a later parse or filter update
can invalidate an existing pending snapshot. Retention cascades notifications
with their source listing, preserving filters and source cursors.

## Ownership and persistence

Every persisted application entity has a UUID `id` primary key and an
`ID uuid.UUID` field in its domain struct: `User`, `ApartmentFilter`, `Message`,
`Introduction`, `SourceCursor`, `SourceMessage`, `Listing`, `ListingParseResult` and `Notification`. Natural keys remain separate
unique constraints for lookup and deduplication. Upserts preserve the stored ID.
Unsaved values may have a zero ID. Existing repositories for dialogue and source
data can generate a UUID for a new row when none is provided. Listings, parse results and notifications require application-generated UUIDs before reaching the repository.
Reads return the stored ID. The migration backfills UUIDs for
existing rows without changing their content or natural keys.

Dialogue messages have an independent numeric `sequence` for stable history
order. Their UUID is identity, not order. Filter equality compares conditions;
cloning preserves the ID. Editable and active filter rows have separate identities,
so saving conditions into another state does not copy the source row ID.

The numeric Telegram ID identifies a private user for lookup and reply delivery.
Registration generates a UUID v4 and uses an atomic upsert to keep the existing
UUID on repeated registration. Startup does not register users.

Each UUID owns one editable filter, one optional active filter and an ordered
message history. Tools cannot select another user. PostgreSQL stores users,
filters and messages; deleting a user cascades to their filters and history.
Filter upserts preserve row IDs. Repository calls use contexts and parameterized
SQL; failures keep their error chain.

Missing users and filters return domain errors. Services treat a missing editable
filter as empty and a missing active filter as inactive. An active empty filter
has no restrictions and differs from an absent filter. Empty history is a
successful empty result; database failures are never treated as missing data.

## Filter changes and activation

`FilterChanges` distinguishes omitted fields from explicit removal: omitted values
stay unchanged, `null` clears a condition, and a supplied range replaces the whole
range. Locations use the canonical Berlin districts and set semantics. Numeric ranges
use an inclusive minimum and exclusive maximum; equal bounds are invalid.
`NotificationLanguage` is metadata and is excluded from filter condition equality.
The confirmed language is stored with the active filter for notification formatting. Copies
isolate returned filters, saved values and prepared snapshots.

The model tools are `read_filter`, `save_filter`, `prepare_activation` and
`activate_filter`. JSON arguments are validated in the service layer. The normal
activation flow is:

1. Save changes to the editable filter; keep the previous active filter.
2. Prepare a snapshot and a canonical summary from saved values.
3. Deliver and save that summary before recording it as displayed.
4. Ask for a separate confirmation; the application handles the answer.
5. Check permission against the snapshot and revision, then save it as active.

Model prose cannot grant activation permission. Changing and restoring conditions
still requires a new summary. Permission is consumed before the active filter is
saved, including when storage fails. Empty filters require the same confirmation.

## Dialogue and concurrency

Each user has a separate chat session, filter service, tool state and permission
guard. The session owner also owns its history. A worker serializes that user's
messages; a shared limit allows different users to run in parallel. Repositories
share a connection pool; mutable session state must not be used concurrently.

PostgreSQL holds accepted user messages, saved replies and filters. Prepared
summaries, permissions, queues, duplicate IDs and blocked flags stay in
memory. A failed reply or history write drops the dialogue. A new session resumes
saved data but requires a new activation summary. Sending replies and saving
history are separate operations, so delivery is not transactional.

Introductions are shared across users in PostgreSQL, with one row per normalized
Telegram language tag (trimmed, lowercase, region preserved; an absent tag uses
English). The embedded introduction prompt hash selects the content version.
A missing or outdated row uses a separate model request without tools or previous
history, then saves the generated text before delivery. Concurrent requests for
the same language share one generation in this process; other languages continue
independently. Cache and generation errors use a built-in English introduction,
which is not cached as a translation. Canceled requests return cancellation.

The introduction reply is delivered and saved as an agent message. This does not
reset tool state or pending activation confirmation.

The OpenAI adapter maps domain messages and tool results to the Responses API.
Requests disable response storage and parallel tool calls. Technical output,
including reasoning, stays within the current tool loop and is not saved in
history. Tool calls and model rounds have per-message limits. Model errors do not
roll back already saved messages or filter changes.

The [embedded prompt](../internal/adapters/openai/prompts/system.txt) guides model
wording and tool use; Go code enforces validation and activation permission.
Replies retain paragraph breaks; the application does not rewrite model prose.
Notification delivery is not implemented.

See [README](../README.md) for setup, settings, commands, checks and runtime limits.
