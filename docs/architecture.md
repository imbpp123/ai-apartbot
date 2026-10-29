# Architecture

Apartbot has console and Telegram chat transports. Users, filters and conversation history are
stored in PostgreSQL using direct SQL queries through pgx.

## Packages

- `cmd/apartbot`: CLI arguments, signals and process exit codes.
- `cmd/migrate`: standalone migration CLI using Goose and pgx.
- `migrations`: embedded SQL migrations and a Goose provider with PostgreSQL advisory locking.
- `internal/app`: environment configuration and dependency assembly.
- `internal/domain`: user, filter and message entities, validation and deep copies.
- `internal/service`: user creation, filter updates, summaries, permission checks, tool execution
  and the chat session. This layer owns repository, model and UI interfaces.
- `internal/repository`: PostgreSQL storage implementations.
- `internal/adapters/openai`: OpenAI SDK, Responses API mapping, tool schemas and prompt.
- `internal/adapters/console`: console input and output.
- `internal/adapters/telegrambot`: bot updates, per-user queues and Telegram delivery.

Dependencies point inward. Domain and services use `github.com/google/uuid` for
UUID values; other external dependencies are not allowed in these layers. Services
depend on domain, not on concrete repositories or SDK types. Only app assembles concrete
components. `internal/architecture_test.go` checks production imports.
Tests live beside their packages.

## Users and ownership

`domain.User` contains an `ID` of type `uuid.UUID` (a 16-byte value) and an optional
`TelegramID` string. Console users leave `TelegramID` empty. The PostgreSQL schema
allows `NULL` and empty Telegram IDs; nonempty `TEXT` values must be unique.
`UserService` generates UUID v4 values with `uuid.NewRandomFromReader`
and an injected random reader and saves the user through `UserStore`.
The app supplies `crypto/rand.Reader`. `PostgresUserRepository` stores users by ID,
returns `domain.ErrUserNotFound` for missing users and rejects duplicate IDs. Empty Telegram
IDs are stored as SQL `NULL` and read as empty strings.

Without `--user-id`, startup creates a new user before the dialogue starts. With
the flag, `UserService.Get` validates the UUID v4 and loads an existing user.
Missing users and lookup errors stop startup without creating another user.
The selected UUID is printed at startup and passed to the filter service and
conversation store. Saved history is included in the next model turn, and tools
read the saved editable and active filters for that user. Data stored in PostgreSQL
survive process restarts. Telegram mode resumes users through their numeric Telegram ID, not a username.

Filter and conversation repositories use `uuid.UUID` keys. Each user has one editable
filter, one optional active filter and one history. At the service boundary, missing
filters mean an empty editable filter or no active filter. An empty history is a
successful empty result. Filter and message values
do not carry owner fields; their repository keys define ownership.

`FilterService` validates and keeps its user ID. `ChatSession` takes its owner from
the filter service in its tools, so history and filters always use the same ID.
Tools read filters through that service and cannot choose a user through arguments.
Each user session needs its own filter service, tool orchestration and permission
guard. Prepared snapshots, revisions, activation permission and call budgets stay
inside that session. PostgreSQL repositories share a connection pool and support
concurrent calls. Foreign keys require an existing user for filter and history
writes. Session state is not safe for concurrent use.

## Apartment filter

All five fields are optional:

- Rental period: `long`, `short` or no restriction.
- Rooms: minimum and/or maximum integer count.
- Price: minimum and/or maximum monthly rent in whole euros.
- Location: any of the 12 canonical Berlin districts (Bezirk).
- Space: minimum and/or maximum integer square meters.

Nil values mean no restriction. An empty filter allows all incoming messages.
Services validate data before writing it. PostgreSQL stores nullable range bounds
in separate columns and locations in `TEXT[]`. A filter row has a generated UUID
and a unique `(user_id, state)` pair. A single `INSERT ... ON CONFLICT` saves or
replaces the condition fields without changing the existing UUID. Editable and
active filters stay independent. Reads and writes preserve canonical district
set semantics and do not expose shared mutable values.

Repository methods accept a context and return errors. Single-row reads return
structures by value, including active filters. They map
`pgx.ErrNoRows` to `domain.ErrUserNotFound` or `domain.ErrFilterNotFound` and add
context with `%w`. Callers use `errors.Is`; services do not depend on pgx errors.
The filter service converts only `ErrFilterNotFound` to its empty or inactive
default. `FilterService.ReadActive` returns an optional pointer: nil for an absent
filter and a non-nil pointer for every saved active filter, including an empty one.
Other read failures and cancellation propagate through their original error chain;
`ReadActive` returns nil on these errors. A missing active row differs from an existing
active row with no conditions. Histories use `WHERE user_id = $1 ORDER BY id`.
Unit tests use local store stubs defined in `_test.go` files. Application code
contains no in-memory repository implementations.

`domain.FilterChanges` uses `Change.Present` to distinguish an omitted field from
explicit removal. Tool JSON is parsed at the service boundary. Omitted fields keep
their values; null clears a field. Supplied ranges replace the complete range.

## Activation and tools

The model can call `read_filter`, `save_filter`, `prepare_activation` and
`activate_filter`. Definitions are in `internal/adapters/openai/tool_definitions.json`
and embedded at build time. Rebuild when this file changes.
`save_filter` uses `strict: false` for optional patch fields. `prepare_activation`
requires `language` (`en`, `ru` or `de`); the prompt selects it from the conversation,
using English for other languages. Other tools use strict empty argument schemas.
The service validates arguments before execution.

1. Edit a filter while the previous active filter remains in use.
2. Prepare and display a canonical summary of all five fields in the chosen language.
3. Record the displayed summary with `RecordSummaryDisplayed`.
4. Accept a separate `да`, `yes` or `ja` in the displayed language through `ConfirmActivation`.
5. Activate the prepared snapshot through the guarded tool.

`нет`, `no` or `nein` in the displayed language refuses activation. English
`yes`/`y` and `no`/`n` work in every supported language. Input containing changes
is a new model message.
Model prose cannot replace the canonical summary. Permission is tied to a copy of
the displayed filter and its revision. Changing and restoring conditions requires
new permission. Every activation attempt consumes permission, even if storage fails.

`BeginTurn` resets the tool budget once per user message. The default limit is six
calls, including failures. Tool failures return structured error codes.

## Model and console

`internal/adapters/openai/prompts/system.txt` is embedded at build time. Rebuild
when it changes. Tests check that the embedded prompt is not empty and uses valid UTF-8.

The shared model prompt asks for short plain text paragraphs, with information
first and a follow-up question in a separate final paragraph after one empty line.
The OpenAI adapter, chat session and Telegram sender keep these paragraph breaks.
The final paragraph offers editing or moving on to activation after saved conditions,
including after an unsupported condition when the saved filter is valid. Supported
conditions that are ambiguous or conflicting must be clarified first. A user's
request to activate starts `prepare_activation`; activation still needs a separate
confirmation after the complete summary.
These rules are part of the prompt; the application does not guess sentence
boundaries or rewrite model prose. Canonical filter summaries keep their existing line layout.

Requests use `store=false` and `parallel_tool_calls=false`. Stored agent messages
map to the assistant API role. Response output items, including reasoning, stay
within the current tool loop and are not stored in conversation history.
The adapter validates completed replies, function arguments and call IDs.

`app.LoadConfig` reads process environment. `app.NewApplication` validates config
and assembles the session. `make run` loads the project root `.env` first; direct
Go commands and the compiled binary use process environment. API key, model and
`DATABASE_URL` are required. The constructor opens and pings a PostgreSQL pool
with a ten-second startup timeout. Failed startup closes the pool; the CLI closes
it on exit. All repository calls use the caller's context. Migrations run separately
before chat startup. See [README](../README.md) for optional settings.

Defaults: six tool calls and eight API rounds per message, 4096 output tokens,
30-second request timeout and no retries. Accepted messages and saved filter
changes survive model errors within the process. `/exit`, EOF and Ctrl+C end the
session. PostgreSQL data survive process restarts. Session and permission state
remain local to each chat; a read failure during an activation check clears permission.
Resuming a user does not restore a prepared summary or activation permission.

## Telegram transport

`apartbot telegram` uses `github.com/go-telegram/bot` with long polling. Startup
checks authentication and rejects an active webhook. Unauthorized or conflicting
polling stops the runtime; other polling errors use the library reconnect loop.
A single synchronous library handler dispatches updates in their received order.
Only private messages from human users with matching sender/chat IDs are accepted.

When no dialogue is active, the adapter looks up the user by Telegram ID. Only
`domain.ErrUserNotFound` triggers registration; other lookup errors stop the turn.
The bot introduces itself after registration, then passes the first text message
to the new dialogue in the same turn. The user does not need to resend it. Commands and attachments use their normal handlers after
registration; `/exit` only closes the dialogue. A known user keeps the same UUID,
filters and history. Explicit `/exit` and blocked chats still require `/start` to
resume within the current process.

`TelegramUserService` owns a narrow `TelegramUserStore` interface. Registration
creates a candidate UUID and calls a single PostgreSQL upsert on the partial unique
Telegram ID index. On a conflict it keeps the existing UUID and Telegram ID.
The same numeric Telegram ID is used for lookup and private replies; the adapter
checks that the incoming private chat ID matches the sender ID. There is no
separate delivery ID. Empty Telegram IDs remain valid for console users.
Migration 00005 removes the redundant `telegram_chat_id` column added by 00004
without changing users, filters or history. Its rollback adds a nullable column
without restoring the dropped values. Applied migrations remain unchanged.

`ChatSession.Handle` processes one message. `NewDialogue` needs only an `Output`
with a context-aware `Write`; `NewChatSession` keeps the existing console UI loop.
Only `app` builds concrete repositories, model adapters and per-user sessions.
Each Telegram session has its own filter service, tool state and permission guard.
The confirmation question is sent after the summary. A failed reply or history
write drops the Telegram session, so a later confirmation needs a new summary.
Each `/start` sends the same introduction and keeps a healthy session; `/exit`
drops it without deleting data. The introduction is static text selected from the
Telegram account language (Russian, German, or English as the fallback). It explains
the purpose, search conditions, confirmation and commands, with an example request.
It does not call the model or enter the saved conversation history. If delivery
fails, the first message is not sent to the model. Existing users resume without
an introduction unless they send `/start`.

A worker owns a bounded queue for each private chat. Workers and session state live
until process shutdown. A shared semaphore limits concurrent turns. Queue overflow
drops new input and sends one notice after processing a turn. The dispatcher keeps
a bounded window of recent update IDs to ignore duplicate updates in this process.
PostgreSQL repositories use the shared pool without extra in-memory repositories.

The sender uses plain text chunks of at most 4096 UTF-16 units, preserving Unicode
characters. It reserves one send per second per chat and at most 25 sends per
second globally. Only explicit 429 errors are retried (up to three attempts using
`retry_after`). Network errors have no automatic retry because delivery may already
have happened. A 403 marks the current worker as blocked until `/start`.
Logs and user-facing runtime errors do not include raw SDK or database errors.

Shutdown cancels polling, model/database requests, send waits and workers before
closing PostgreSQL. Queued input is not durable: the SDK can confirm updates before
the application saves a turn. No exactly-once guarantee is made for crashes.
Use one bot process and one active writer per internal user. Console access with
`--user-id` is still supported, but simultaneous console and bot edits for the same
user are outside this session model. Channel reading is not part of this adapter.
