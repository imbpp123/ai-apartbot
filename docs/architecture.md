# Architecture

## Package boundaries

| Package | Responsibility |
| --- | --- |
| `cmd/apartbot` | CLI, logging and shutdown |
| `cmd/migrate` | Standalone migration CLI |
| `migrations` | Embedded SQL and Goose provider |
| `internal/app` | Configuration, database pool, assembly and client lifecycle |
| `internal/observability` | Sentry lifecycle, log export, panic capture and telemetry privacy |
| `internal/domain` | Entities, validation, filter changes and pure matching |
| `internal/service` | Registration, dialogue, parsing, matching and notifications |
| `internal/repository` | Parameterized PostgreSQL access through pgx |
| `internal/adapters/berlinflats` | Deterministic source parser |
| `internal/adapters/openai` | Responses API, prompts and tool schemas |
| `internal/adapters/telegrambot` | Polling, user workers and shared sender |
| `internal/adapters/telegramaccount` | MTProto authorization and source readers |

Services own the small interfaces they consume; implementations do not export
interfaces solely for consumers. Only app assembles concrete dependencies.
Domain allows no external dependency except UUID. [Architecture tests](../internal/architecture_test.go)
enforce imports. Tests live beside the code they cover.

## State ownership

See [project rules](../AGENTS.md) for UUID identity and coding requirements.
Natural keys remain unique constraints; upserts preserve stored UUIDs. Dialogue
sequence is independent from message identity. Legacy dialogue/source repositories
can assign a missing ID; new listing/result/notification writes require IDs generated
by the application before saving. Editable and active filters have separate IDs.

A user UUID owns editable/active filters and ordered dialogue history; tools
cannot choose another owner. Missing editable filters mean empty conditions;
missing active filters mean inactive. Storage errors are not absence. Copies
isolate snapshots and mutable state; repository errors preserve their cause.

One worker serializes each user's turns; a shared limit permits users in parallel.
Prepared summaries, revision permissions, queues and duplicate tracking stay in
memory. PostgreSQL owns accepted history, filters, source data and notification
claims. Sending and recording a reply are separate operations; failure resets the
dialogue session but retains saved data. Cancellation stops workers before the
shared pool closes.

## Activation and model boundary

`FilterChanges` distinguishes omission, explicit null removal and replacement.
The room condition is either an exact count or a half-open integer range.
Changing it replaces the entire previous room condition.
Locations use canonical Ortsteil names with set semantics. Whole districts are
not filter values. Listing locality is parsed from complete address components;
district metadata only disambiguates names and never broadens matching. Missing
or ambiguous locality is valid listing data but cannot satisfy a location condition.
The catalog follows the [Berlin district/locality directory](https://www.berlin.de/sen/wohnen/_assets/service/strassenverzeichnis-zum-mietspiegel-2024.pdf).
Area fields remain for storage/cloning but
are excluded from condition validation, equality, dialogue tools and new snapshots.
Notification language is metadata, not a filter condition.

The tools are `read_filter`, `save_filter`, `prepare_activation` and `activate_filter`.
A saved summary must be delivered and recorded before permission is granted for
its snapshot/revision. A separate user confirmation consumes that permission
before active-filter storage, including on storage failure. Changing and restoring
values still needs a new summary. The model cannot grant permission itself.

OpenAI Responses requests disable response storage and parallel tools. Technical
output remains inside the tool loop, not conversation history. Embedded prompts
guide wording; Go code enforces limits, validation and activation. Introductions
are generated without tools, cached by normalized Telegram language and prompt hash,
and shared across users. Concurrent identical requests share generation; errors
use an uncached built-in English fallback.

## Telegram and source pipeline

One process runs bot and personal-account clients under a shared cancellation
group. Failure or unexpected exit of either stops both. Personal authorization
uses gotd FileStorage; session migration is an operator action described in
[deployment](deployment.md). There is no separate account/source binary.

The account owns a narrow source-store interface and a reader per resolved peer.
Account/source identity isolates cursors and messages; aliases resolve to one
reader. Freshness and retention policy is defined in [usage](usage.md#sources-and-matching).
Stale/outgoing/service messages may advance a cursor without being stored; cursors
never move backwards. Inserts are idempotent, but a source sync is not one transaction.

Collection invokes parsing/matching even after an individual collection failure.
Parsers return a validated listing, known non-listing or review error. Listing and
parse-result IDs are stable; one statement saves both atomically. Parser versions
and explicit pending state permit reprocessing only inside the freshness window.
A later failed parse can retain an old listing as audit data; matching/delivery
must require the current result to be parsed. Sources without a parser remain raw.

Matching is a pure domain operation. A batch saves pending notifications and its
completion marker atomically, including no-match batches. It pages active users
instead of loading all subscribers. Acceptance notifications have independent
source-message identity and do not share normal URL deduplication.

## Delivery

The worker claims one due row, ordered by expiry/creation, using a fresh UUID and
30-second lease. Expired claims can be reclaimed; exhausted/expired work is finalized.
It rechecks current state after waiting for the shared sender, then releases database
locks before contacting Telegram. Request timeout is ten seconds and bounded by
claim/source expiry. The shared sender serializes chats and coordinates cooldowns.
The service rebuilds URL actions from the rechecked listing and language; the
Telegram adapter renders them as inline buttons. Actions are not stored separately.

States are pending, sending, sent, expired, cancelled and failed. After a confirmed
send, only saving its result retries; shutdown allows five seconds for that write.
A recipient epoch prevents an old forbidden response from blocking a user after a
new /start. [Usage](usage.md#delivery-and-restart-limits) owns the user-visible retry
and delivery guarantees. SQL and migrations remain the source for storage details.

## Error monitoring

The bot sets up optional Sentry after help/version handling and before configuration.
The command owns cleanup directly so root panics flush once. Every app-owned
goroutine/callback defers `observability.Recover`; it captures, flushes and rethrows.
Dependency goroutines, fatal runtime errors and forced termination are outside that
recovery boundary. Domain/service/repository do not depend on monitoring.

Before sending, monitoring reconstructs an event from an allowlist of operation names,
build metadata and source frames. Raw errors/panics, arbitrary attributes, user data,
requests, breadcrumbs, locals, source context and absolute paths are discarded.
The same slog handler exports INFO and higher through the installed Sentry logger,
using a separate empty scope bound to that client. A `BeforeSendLog` callback rebuilds
each log from approved event names and fixed build metadata, including logs emitted
directly through the SDK. Local handler levels and write failures do not suppress
remote records. Error records still create error events as well as structured logs.
[Configuration](configuration.md#logs-and-sentry) owns runtime settings and limits.

## Saved UI translations

A shared service loads versioned translation catalogs from PostgreSQL before workers
start. Missing catalogs are generated during filter preparation, validated and
saved with application-generated UUIDs. The version hashes the translation prompt
and English key/parameter contract. Existing English, Russian and German texts
are built in; Russian and German are saved on first preparation without a model call.
Concurrent preparation requests for one language share generation in this process.
Crashes and failed requests may cause another generation attempt.

Matching and final notification delivery use memory-only catalog lookup. The
application renders values, warnings, range bounds and both listing/map links;
the model only translates fixed text. The listing button label is translated;
Google Maps keeps its name. Invalid or unavailable translations use English and
are not saved as successful translations. Cancellation remains an error.
Catalog validation checks structure and parameters, not linguistic accuracy.
