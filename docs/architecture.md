# Architecture

## Package boundaries

| Package | Responsibility |
| --- | --- |
| `cmd/apartbot` | CLI, logging setup and shutdown signals |
| `cmd/migrate` | Standalone migration CLI |
| `migrations` | Embedded SQL and Goose provider |
| `internal/app` | Configuration, PostgreSQL pool, dependency assembly and client lifecycle |
| `internal/observability` | Sentry lifecycle, error log forwarding, panic capture and telemetry privacy |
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

## Error monitoring

The bot command initializes optional Sentry monitoring after help/version parsing
and before application configuration. The release comes from the embedded build
version; the commit is a separate tag. The command defers the returned cleanup
directly, so a root panic is captured with one flush. Monitoring observes error-level slog records
without changing local log output. It does not receive domain entities or messages.

Every new application-owned goroutine and callback entered by a transport must
defer `observability.Recover`. It captures a panic in that same goroutine, waits
up to five seconds for delivery, and rethrows the original value. Dependency-owned
goroutines require their own recovery boundary. Runtime fatal errors and forced
process kills are outside this recovery mechanism.

Before sending, monitoring builds a new event with only approved operation names,
build metadata and source frames. It excludes arbitrary log attributes, raw errors,
panic values, user data, request data, breadcrumbs, attachments, frame variables,
source context and absolute paths. App and Telegram adapters may use this boundary;
domain, service and repository packages remain independent of monitoring.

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
are not global. Raw source messages go to `source_messages`, separate from user
dialogue history. Imports read IDs after the saved cursor and accept only messages sent within the
last five minutes, including a first connection with no cursor. Outgoing messages in normal sources and service events are skipped, but their
IDs can advance the cursor. Inserts are idempotent. The reader stops pagination at stale history. The cursor advances after recent
pages are saved, including IDs skipped for age; partial writes repeat safely
after failures or restarts. A stored
cursor never moves backwards. There is no atomic transaction for a complete
source sync, and downstream code must not use receipt order as message order.
Source edits, source deletions and media downloads are not implemented. Account messages never enter the user dialogue handler.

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
current result status `parsed`. Delivery checks this result again before sending.

## Listing matching and notifications

`domain.MatchListing` is a pure function returning `matched`, `not_matched` or
`insufficient_data` with a reason code. All configured conditions are combined
with AND; selected districts are combined with OR. Numeric ranges include the
minimum and exclude the maximum. Area restrictions are disabled for both known
and unknown areas, including validation of old stored bounds. An unknown district
blocks a match when locations are restricted. Other conditions still apply.
Invalid legacy filters are skipped and logged by ID without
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
reprocessing while the retained row exists. Matching preserves existing notification text, snapshot and UUID; delivery
refreshes the snapshot and text before its next attempt. Storage, ID or callback failures roll back the entire batch.

`Notification` is separate from dialogue `Message`; matching does not modify chat
history or call the Telegram sender. Retention cascades notifications with their
source listing, preserving filters and source cursors.

## Notification delivery

`service.NotificationDelivery` owns the queue workflow and narrow store/sender
interfaces. `telegrambot.Runtime` starts this worker only after bot startup checks,
alongside polling, under the same cancellation context. A fatal delivery error
stops polling and then the whole application. App supplies the PostgreSQL delivery
repository and the same sender used by dialogue replies.

The repository claims one due row with `FOR UPDATE SKIP LOCKED`, earliest expiry
first, commits the `sending` state, and returns a UUID claim token with a 30-second
lease. Tokens are generated in service, never by PostgreSQL. Only the current
claim owner can prepare or finish an attempt. Stale leases are recoverable;
expired or exhausted rows become terminal without an API call. Recovery does not
reset the attempt count or notification expiry.

The adapter acquires the shared per-chat send gate and rate limit before invoking
the service's preparation callback. A short repeatable-read transaction locks the
notification and reads the current listing, source, parse result, recipient and
active filter with row locks. Service applies `MatchListing` again, checks the
recipient and URL, and formats updated content. An eligible attempt atomically
refreshes text, filter snapshot and expiry, increments attempts, and renews the
lease. Missing active filters remain distinct from empty active filters.
Concurrent changes cause serialization failures and retry; no database lock is
held over a Telegram request. Requests are bounded by expiry, the original claim
deadline and a 10-second transport timeout.

Notifications use exactly one `sendMessage` request per attempt, with no nested
adapter retry loop. The formatter trims only the address using UTF-16 units and
keeps URLs and warnings intact. Dialogue replies retain their chunking and 429
retry behavior. Both paths share global/per-chat pacing and a chat gate held for
a complete reply, so their message chunks cannot interleave. A 429 also updates
a shared cooldown; already waiting calls reserve a new slot after the cooldown.

The adapter maps Telegram errors to safe service codes without forwarding raw
error descriptions or token-bearing URLs. Transient sends retry through a stored
`next_attempt_at`; attempts are limited to three. Permanent failures finalize
only that notification. `Finish` saves the outcome with the claim token and, for
a forbidden response, persists the recipient block atomically. Successful sends
store Telegram message ID and time. If saving an acknowledged send fails, the
worker retries this write rather than sending again, and makes one bounded final
write during shutdown. A process crash or lost response can still cause duplicates.

Recipient block state is stored on `users`. `/start` reuses the user UUID, clears
the block and increments `telegram_delivery_epoch`. Attempts capture that epoch;
late forbidden responses only block the same epoch. Dialogue sends consult the
same state and persist forbidden responses. No filter is removed by blocking.

Terminal delivery rows remain until source retention removes them. The existing
unique `(user_id, url)` remains the notification identity constraint. No delivered
notification is appended to LLM dialogue history.

## Acceptance source

`TELEGRAM_ACCEPTANCE_CHAT` is an explicit private invite, resolved with
`messages.checkChatInvite` only when it returns an already-joined channel. No
import/join API is used and invite hashes are not logged. The reader uses that
channel's ID and access hash, labels it with a reserved acceptance source name,
and accepts own outgoing posts only in this reader. Duplicate configuration as a
normal source is rejected before readers start. The five-minute send-time rule,
persistent cursor and monthly retention are shared with normal sources.

App routes this source exclusively to `service.AcceptanceProcessor`, without
calling general matching. The processor reuses the deterministic parser and the
same parse-result builder, `MatchListing`, listing formatter and outbox delivery.
`PostgresAcceptanceRepository` locks pending source messages in a repeatable-read
transaction, looks up the source account as recipient, and saves parse results,
listings and reports atomically. Missing recipient registration leaves work for
retry; missing or invalid active filters produce explicit diagnostic reports.

Reports are `Notification` rows with `kind = 'acceptance'`, a source-message foreign
key and a nullable listing reference so parse failures can also be delivered.
Their unique `(user_id, source_message_id)` is separate from normal notifications'
partial unique `(user_id, url)` index. Each new copy can be tested, while retries
of the same imported message preserve its report identity. All report UUIDs are
generated in service code.

Delivery reads the current parse status, source age, recipient and active filter
and rebuilds the report before sending. It verifies that the recipient Telegram
ID equals the source account ID. Diagnostic reports can describe invalid filters
or negative matches; these do not grant permission to send a normal listing.
Source expiry, recipient blocking and transport failure handling remain shared.
Reports include explicit test labels and never enter dialogue/LLM history.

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
`Space` is retained for database storage and cloning, but is excluded from
validation, condition equality, JSON tool results and new notification snapshots.
Area cannot be changed through dialogue tools and is omitted from introductions,
filter summaries, notifications and acceptance reports. Listing area can still be
parsed and saved; no external page loader is used.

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
Notifications are delivered independently of dialogue turns.

See [README](../README.md) for setup, settings, commands, checks and runtime limits.
