# Architecture

## Package boundaries

| Package | Responsibility |
| --- | --- |
| `cmd/apartbot` | CLI, logging setup and shutdown signals |
| `cmd/migrate` | Standalone migration CLI |
| `migrations` | Embedded SQL and Goose provider |
| `internal/app` | Configuration, PostgreSQL pool, dependency assembly and client lifecycle |
| `internal/domain` | Entities, validation and typed filter changes |
| `internal/service` | Registration, filter editing, activation and dialogue |
| `internal/repository` | PostgreSQL repositories using pgx and direct SQL |
| `internal/adapters/openai` | Responses API mapping, tool schemas and prompt |
| `internal/adapters/telegrambot` | Polling, per-user queues and reply delivery |
| `internal/adapters/telegramaccount` | Personal MTProto account login and session storage |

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

The personal client currently connects without subscribing to updates. Reading
selected source groups, storing their messages, extracting listings and matching
active filters are the next steps. They belong to the same application; account
messages must not enter the user dialogue handler.

## Ownership and persistence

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
range. Locations use the canonical Berlin districts and set semantics. Copies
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
Listing ingestion, matching and notification delivery are not implemented.

See [README](../README.md) for setup, settings, commands, checks and runtime limits.
