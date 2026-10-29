# Architecture

Apartbot is a Go console application. All user, filter and conversation data live in
memory until the process exits.

## Packages

- `cmd/apartbot`: CLI arguments, signals and process exit codes.
- `cmd/migrate`: standalone migration CLI using Goose and pgx.
- `migrations`: embedded SQL migrations and a Goose provider with PostgreSQL advisory locking.
- `internal/app`: environment configuration and dependency assembly.
- `internal/domain`: user, filter and message entities, validation and deep copies.
- `internal/service`: user creation, filter updates, summaries, permission checks, tool execution
  and the chat session. This layer owns repository, model and UI interfaces.
- `internal/repository`: in-memory user, filter and conversation storage implementations.
- `internal/adapters/openai`: OpenAI SDK, Responses API mapping, tool schemas and prompt.
- `internal/adapters/console`: console input and output.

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
The app supplies `crypto/rand.Reader`. `InMemoryUserRepository` stores users by ID,
returns an explicit found flag on reads and rejects duplicate IDs.

Every console start creates a new user before the dialogue starts. A generation
or storage error stops startup before console input or model calls. User data is
not restored between runs. Telegram identity mapping is outside this change.

Filter and conversation repositories use `uuid.UUID` keys. Each user has one editable
filter, one optional active filter and one history. Missing entries return an empty
editable filter, no active filter and an empty history. Filter and message values
do not carry owner fields; their repository keys define ownership.

`FilterService` validates and keeps its user ID. `ChatSession` takes its owner from
the filter service in its tools, so history and filters always use the same ID.
Tools read filters through that service and cannot choose a user through arguments.
Each user session needs its own filter service, tool orchestration and permission
guard. Prepared snapshots, revisions, activation permission and call budgets stay
inside that session. Repositories can be shared between users in sequential use;
they do not validate user existence or support concurrent access.

## Apartment filter

All five fields are optional:

- Rental period: `long`, `short` or no restriction.
- Rooms: minimum and/or maximum integer count.
- Price: minimum and/or maximum monthly rent in whole euros.
- Location: any of the 12 canonical Berlin districts (Bezirk).
- Space: minimum and/or maximum integer square meters.

Nil values mean no restriction. An empty filter allows all incoming messages.
`InMemoryFilterRepository` and `InMemoryConversationRepository` store values
without validation. Calling services validate data before writing it.
Repositories copy values on reads, writes and activation, including nested ranges
and district slices. Editable and active filters stay independent.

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

Requests use `store=false` and `parallel_tool_calls=false`. Stored agent messages
map to the assistant API role. Response output items, including reasoning, stay
within the current tool loop and are not stored in conversation history.
The adapter validates completed replies, function arguments and call IDs.

`app.LoadConfig` reads process environment. `app.NewApplication` validates config
and assembles the session. `make run` loads the project root `.env` first; direct
Go commands and the compiled binary use process environment. API key and model
are required. See [README](../README.md) for optional settings.

Defaults: six tool calls and eight API rounds per message, 4096 output tokens,
30-second request timeout and no retries. Accepted messages and saved filter
changes survive model errors within the process. `/exit`, EOF and Ctrl+C end the
session. Repositories support separate users, not concurrent access.
