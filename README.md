# Apartbot

A Go application with console and Telegram chats for configuring and activating
apartment search filters in Berlin. Uses Go 1.27.3 and the OpenAI Go SDK v3.89.0 with the Responses API.

## Run

From this directory:

```sh
make setup
# Set OPENAI_API_KEY, OPENAI_MODEL and DATABASE_URL in .env.
docker compose up -d --wait
make migrate-up
make run
```

`make run` loads `.env` from the project root. `make setup` creates it from
`.env.example` without replacing an existing file. Values use shell syntax.
The model must support Responses API function tools. There is no default model.
Direct `go run ./cmd/apartbot chat` and the compiled binary use process environment.
Go can download the required toolchain automatically when GOTOOLCHAIN=auto.

`OPENAI_API_KEY`, `OPENAI_MODEL` and `DATABASE_URL` are required. Optional environment settings:

| Variable | Default | Allowed values |
| --- | --- | --- |
| `OPENAI_REQUEST_TIMEOUT` | `30s` | Positive Go duration, such as `500ms` or `1m` |
| `OPENAI_MAX_RETRIES` | `0` | Integer, zero or greater |
| `OPENAI_MAX_OUTPUT_TOKENS` | `4096` | Positive integer |
| `APARTBOT_MAX_TOOL_CALLS` | `6` | Positive integer |
| `APARTBOT_MAX_MODEL_ROUNDS` | `8` | Positive integer |

Values are trimmed. Empty optional values use the defaults. Invalid values stop
startup with an error. `--help` and `-h` work without configuration.

```sh
make build
./bin/apartbot --help
```

To resume a user, pass the UUID shown as `User ID` at startup:

```sh
make run ARGS='--user-id 00000000-0000-4000-8000-000000000001'
# Or use the compiled binary with process environment settings:
./bin/apartbot chat --user-id 00000000-0000-4000-8000-000000000001
```

Replace the example UUID with an existing user's UUID v4. `chat` is optional for
the binary. `--user-id=UUID` also works. An invalid UUID or a user not found in
PostgreSQL stops startup without creating a new user.

Describe apartment requirements, then ask to finish. All five fields are optional.
The complete saved filter, activation question and activation result use the
conversation language: Russian, English or German. Other languages use English.
A separate `да`/`нет`, `yes`/`no` or `ja`/`nein` confirms or refuses activation
in the displayed language. English `yes`/`y` and `no`/`n` also work in all three.
Other input goes to the model, including `да, но измени цену на 900`.
`/help`, `/exit`, EOF and Ctrl+C are supported.
Without `--user-id`, startup creates and saves a new user with a UUID v4. With the
flag, it loads the existing user and uses that UUID for filters and conversation
history. The next model turn includes the saved history, and filter tools read
the saved editable and active filters. Old messages are not replayed in the terminal.
Users, filters and history survive process restarts. Activation permission stays
local to each session and requires a new summary and confirmation after restart.
Telegram mode finds the same user by their numeric Telegram ID.

## Telegram bot

Create a bot with `@BotFather` and set `TELEGRAM_BOT_TOKEN` in `.env`. Use one bot
instance per token. Only private text chats are supported. Channel reading and
personal Telegram account login are not included.

```sh
make setup
docker compose up -d --wait
make migrate-up
make telegram
```

For the compiled binary, supply process environment settings and run
`./bin/apartbot telegram`. Console commands remain `make run` and
`./bin/apartbot chat --user-id UUID`. The user flag is only for console mode.
`./bin/apartbot telegram --help` works without credentials.

Telegram requires `DATABASE_URL`, `OPENAI_API_KEY`, `OPENAI_MODEL` and
`TELEGRAM_BOT_TOKEN`. Optional settings:

| Variable | Default | Meaning |
| --- | --- | --- |
| `APARTBOT_MAX_CONCURRENT_TURNS` | `4` | Maximum chat turns running at once; positive integer |
| `APARTBOT_USER_QUEUE_SIZE` | `16` | Waiting messages per user; positive integer |

The bot uses long polling, so it needs outgoing HTTPS access but no public server.
Startup checks the bot token and rejects an active webhook. Remove an old webhook
before switching the same bot to polling. Token and database credentials are not
printed in bot errors or logs.

- The first private text message creates a missing user and is processed right
  after a short introduction from the bot. No `/start` is required, and the user
  does not need to resend the message.
- `/start` is optional: it creates or resumes a user and introduces the bot. Repeated
  `/start` keeps the active dialogue and its pending confirmation.
- The introduction explains the bot’s purpose, supported search conditions,
  confirmation and commands, with an example request. It uses the Telegram account
  language: Russian or German, with English for other or missing language codes.
  Known users do not get it again unless they send `/start`.
- `/help` shows the dialogue instructions.
- `/exit` closes this user's dialogue in the current process. `/start` opens it
  again. Filters and history stay in PostgreSQL; the active filter is not disabled.
- Known users resume their saved filters and history by sending a message,
  including after a bot restart. A failed database lookup or registration returns
  a retry notice; the message is not sent to the model before registration succeeds.
- Other chat types are ignored. Files, photos and voice messages get a text-only
  notice; a missing user is also registered on that first attachment or command
  (except `/exit`, which only closes the dialogue). Long replies are split into
  plain text messages without Markdown parsing.

Model replies use short plain text paragraphs. Information comes first, then an
empty line and a follow-up question in its own final paragraph, when needed.
After saving conditions, the final paragraph offers both editing and moving on to
activation, with a clear action word such as "activate". The same choice is offered
after an unsupported condition when the saved filter is valid; ambiguous supported
conditions are clarified first. A request to activate shows the complete summary
and still needs a separate confirmation.
The shared model prompt also applies this layout in console mode. Paragraph breaks
are kept in Telegram replies and saved history. Rebuild and restart after changing
the embedded prompt.

Users have separate dialogue and activation state. Messages run in order per user;
different users can run in parallel. An overflowing queue drops new messages and
sends a notice after the current turn. Wait for the reply and resend skipped text.
Telegram 429 errors use `retry_after`, with at most three send attempts. Other
send errors are not retried because the server may already have accepted the reply.
Blocked chats are skipped until a new `/start` in this process.

Data survive restarts, but queues, recent update IDs, stopped/blocked flags and
activation permission stay in memory. Activation requires a new summary after a
restart or failed delivery. Duplicate updates are ignored within a bounded window
of 4096 private updates per process. Polling can acknowledge updates before their
turn is saved; an abrupt stop can lose queued input. This is not a durable message
queue and does not provide exactly-once delivery. Sessions are kept until shutdown.
Do not edit the same user through console and Telegram at the same time, or run
multiple writers for the same user. Database concurrency does not coordinate
in-memory session permission between processes.

## Local PostgreSQL

Start PostgreSQL 18 with Docker Compose:

```sh
docker compose up -d --wait
```

The default connection URL is
`postgresql://apartbot:apartbot@127.0.0.1:5432/apartbot?sslmode=disable`.
The port is available only on the local machine. These credentials are for local
development. Override `POSTGRES_DB`, `POSTGRES_USER`, `POSTGRES_PASSWORD` and
`POSTGRES_PORT` in `.env` if needed; see `.env.example`. Compose works without
these settings by using the defaults above. Database, user and password settings
apply only when the data volume is empty. Changing them later does not update
an existing database.

Open a database console:

```sh
docker compose exec postgres sh -c 'exec psql -U "$POSTGRES_USER" -d "$POSTGRES_DB"'
```

Restart or stop PostgreSQL:

```sh
docker compose restart postgres
docker compose down
```

Data live in the named `postgres_data` volume and survive container restarts,
recreation and `docker compose down`. Do not use `docker compose down -v` if you
want to keep the data: it deletes the volume. For PostgreSQL 18, the volume is
mounted at `/var/lib/postgresql`, as described in the
[official image documentation](https://hub.docker.com/_/postgres).

The application connects to PostgreSQL using `DATABASE_URL`. Apply migrations
before starting the chat. Database connection and initial user creation failures
stop startup; there is no fallback to in-memory storage.

## Database migrations

Migrations use Goose v3.29.0 and the pgx v5.11.0 PostgreSQL driver. Set
`DATABASE_URL` in `.env`; the local default is in `.env.example`. If the database
name, user, password or port changes, update the URL too. URL-encode special
characters in URL credentials. Migration commands do not need OpenAI settings.

```sh
make migrate-up
make migrate-status
```

`make migrate-up` applies pending SQL files in numeric order and records their
versions in `goose_db_version`. Each migration runs in a transaction. A PostgreSQL
advisory lock prevents concurrent migration runs. Run migrations before starting
the application; chat startup does not run them automatically.

`make build` also creates `bin/migrate`. SQL files are embedded in that binary, so
it works from any directory. The binary reads `DATABASE_URL` from the process
environment, while Make targets load `.env`. Connections have a 10-second timeout;
each command has a five-minute limit and supports Ctrl+C.

```sh
./bin/migrate --help
./bin/migrate up
./bin/migrate status
```

`make migrate-down` or `./bin/migrate down` rolls back **one** migration. The
initial Down migrations drop their tables and delete their data. Rollbacks do not
restore data. Never edit a migration already applied to a shared database; add the
next numbered SQL file with `-- +goose Up` and `-- +goose Down` sections instead.

The schema contains:

- `users`: UUID primary key and optional `telegram_id` stored as `TEXT`.
  The Telegram ID is used both for account lookup and private message delivery.
  Multiple `NULL` and empty values are allowed; nonempty values must be unique.
- `filters`: UUID primary key generated on first insert, a user foreign key and a
  unique `(user_id, state)` pair. All five filter conditions are optional; range
  bounds use nullable columns and locations use `TEXT[]`. Checks validate range
  bounds; application code validates state, rental period and location values.
  Saving uses an atomic upsert and keeps the existing UUID on updates. Editable
  and active rows are saved independently.
- `messages`: per-user history with a role and nonblank content. Application code
  validates role values.
  Read history with `WHERE user_id = $1 ORDER BY id`; an index supports this query.

Filters and messages reference their user and are deleted when that user is
deleted. A conversation is the user's ordered message history, so there is no
separate conversation table. Repositories use direct parameterized SQL through
pgx, with no ORM. Telegram registration uses an atomic upsert on the existing Telegram ID index.
It keeps the original UUID on repeated registration. Private chat IDs match user
IDs, so no second delivery ID is stored. Migration 00005 removes the redundant
`telegram_chat_id` column added by 00004. Run `make migrate-up` to update an existing
database; users, Telegram IDs, filters and history are kept. A rollback restores
only the nullable column, not its old values.

PostgreSQL integration tests cover migrations, repositories and application wiring.
They use unique temporary schemas and remove only those schemas after the tests.
Use a test database with schema creation permissions:

```sh
TEST_DATABASE_URL='postgresql://apartbot:apartbot@127.0.0.1:5432/apartbot?sslmode=disable' make test-integration
```

Without `TEST_DATABASE_URL`, regular tests skip PostgreSQL integration checks.

## Structure and behavior

- `cmd/apartbot`: CLI entry point and signal handling.
- `cmd/migrate`: standalone Goose migration command.
- `migrations`: numbered SQL files and their embedded Goose provider.
- `internal/domain`: user, filter and message entities, validation, deep copies and typed
  partial changes. No SDK, JSON parsing, console or storage dependencies.
- `internal/service`: filter and chat use cases, permission checks, tool orchestration,
  summaries and the interfaces for repositories, the model and the UI.
- `internal/repository`: PostgreSQL repositories.
- `internal/adapters/openai`: OpenAI SDK client, tool schemas, Responses API mapping,
  response validation and embedded prompt.
- `internal/adapters/console`: console input and output.
- `internal/adapters/telegrambot`: bot polling, per-user queues and reply delivery.
- `internal/app`: configuration and dependency assembly.

The CLI loads `app.Config` from the environment and passes it to
`app.NewApplication` with the process context. The constructor validates the
configuration, opens a PostgreSQL pool and checks connectivity with a ten-second
startup timeout. It loads the user selected by `--user-id` or creates a new user
before building the chat session. Lookup and creation errors stop startup and close the pool. `Application.Run`
starts the chat session; the CLI calls `Application.Close` on exit.

Repository methods receive a context and return errors, including reads. Single-row
reads return structures by value. Missing
user rows return `domain.ErrUserNotFound`; missing filter rows return
`domain.ErrFilterNotFound`. These errors support `errors.Is` through wrapping.
The filter service treats a missing editable filter as empty. Only its active
filter result is optional: nil means inactive, while a pointer to an empty filter
means active without conditions. An empty history returns an empty slice without an error.
Database failures and cancellation keep their original error chain and are not
treated as missing data. Ctrl+C cancels pending database operations. Failed filter
checks invalidate activation permission.

`domain.User` also has an optional `TelegramID` string; console users leave it empty.
`UserService` generates UUID v4 values with `github.com/google/uuid` and a random
source provided by the app (`crypto/rand.Reader`). The user repository rejects duplicate IDs. Filter and
conversation repository methods require a `uuid.UUID`. Each user has one
editable filter, one active filter and one message history. A chat session uses
the owner of its filter service for history as well. Tool arguments do not select
a user. Prepared summaries, activation permission and tool budgets belong to each
session. Separate users must use separate sessions with their own service and guard.

Dependencies point inward: `service` and `repository` depend on `domain`;
external adapters implement interfaces owned by `service`. Only `app` assembles
concrete repositories, adapters and services. Service code does not import repository
implementations or the OpenAI SDK. Tests stay beside the package they cover.
`internal/architecture_test.go` checks these dependency rules for production imports.

`domain.FilterChanges` distinguishes omitted fields from explicit removal through
`Change.Present`. Tool JSON is converted to these changes at the service boundary.
The chat session passes opaque model output and typed tool results through the model
interface. The OpenAI adapter alone maps those results to `function_call_output`.
Canonical localized summaries are formatted in the service layer from saved values.
The model selects the summary language through `prepare_activation.language`.

The prompt is embedded at build time, so the binary runs from any directory.
Edit `internal/adapters/openai/prompts/system.txt` and rebuild to change it.

Omitted patch fields keep their values. Null clears a condition. Supplied ranges
replace the full range. Districts use the 12 canonical Berlin Bezirk names and set
semantics. Copies isolate returned data, prepared snapshots and stored filters.
Changing and restoring a filter still requires a new summary and permission.
Permission is consumed even if activation storage fails. The previous active filter
stays in use while editing. Empty filters need confirmation and allow all messages.

Default limits are six tool calls per message (including failed calls), eight API rounds, 4096 output tokens, 30-second request timeout, no retries.
Requests use `store=false` and `parallel_tool_calls=false`. Response output items,
including reasoning, are kept within the current tool loop only. Accepted messages
and saved filter changes survive API errors. API errors do not print credentials.
PostgreSQL repositories share a pool and support concurrent calls. Session and
permission state remain local to each chat and are not safe for concurrent use.
Unit tests use local store stubs defined only in `_test.go` files; there are no
in-memory repository implementations in application code.

## Checks

Install golangci-lint v2.14.0 or newer, built with a compatible Go version.
On macOS: `brew install golangci-lint`. See the
[official installation instructions](https://golangci-lint.run/docs/welcome/install/local/).
`make lint` runs golangci-lint with `.golangci.yml`; `make check` also runs race
tests and checks formatting. Set `GOLANGCI_LINT` to use another binary path.

```sh
make check
make coverage
```

Unit tests use fake repositories, models and an in-memory HTTP transport. Telegram
checks include commands, queues, duplicate updates, Unicode message splitting,
rate limits, delivery errors, cancellation and private logs. No API
key or running database is needed for unit tests after modules and the Go toolchain
have been downloaded. Tests cover filter
validation, copies, partial updates, permission, tool budgets, response parsing,
SDK requests, CLI and dialogue behavior. They also check dependency direction and
typed partial updates without JSON or an SDK. `make test-integration` additionally
checks PostgreSQL persistence across connections, ownership, nullable fields,
atomic upserts, cancellation and full console and Telegram save/prepare/activate dialogues with fake HTTP responses.
They also check first-message registration and processing without `/start`,
concurrent Telegram registration, delivery using the Telegram user ID, and removal of the redundant column without losing user data.

See [architecture](docs/architecture.md) and [implementation plan](docs/plan.md).
Official versions: [Go releases](https://go.dev/dl/) and
[OpenAI Go SDK](https://developers.openai.com/api/reference/go).
