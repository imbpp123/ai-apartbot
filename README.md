# Apartbot

A Go Telegram bot that saves and activates apartment search filters for Berlin
using OpenAI and PostgreSQL. One process runs two Telegram clients: the bot for
user dialogues and a personal MTProto account that collects source chat messages.
Listing extraction, matching and notifications are not implemented yet.

## Quick start

Requirements: Go (version in [go.mod](go.mod)), Docker with Compose, an OpenAI API
key, a Telegram bot token from `@BotFather`, and personal Telegram API credentials
from [my.telegram.org/apps](https://my.telegram.org/apps).

```sh
make setup
```

This downloads Go modules and creates `.env` from [.env.example](.env.example)
without replacing an existing file. Set `OPENAI_API_KEY`, `OPENAI_MODEL` and
`TELEGRAM_BOT_TOKEN`, `TELEGRAM_API_ID` and `TELEGRAM_API_HASH`; check `DATABASE_URL`. The model must support Responses API
function tools; there is no default model. Use shell syntax in `.env` and quote
values with spaces or special characters.

```sh
docker compose up -d --wait
make migrate-up
make run
```

Make targets for running the bot and migrations load `.env` from the project
root. `make telegram` is an alias for `make run`.

To build binaries:

```sh
make build
./bin/apartbot --help
./bin/migrate --help
```

Binaries use process environment and do not load `.env`. `apartbot` and
`apartbot telegram` start the same bot. Help works without credentials. The prompt,
tool schemas and SQL migrations are embedded; rebuild after changing them.

## Configuration

Required: `OPENAI_API_KEY`, `OPENAI_MODEL`, `TELEGRAM_BOT_TOKEN`, `DATABASE_URL`,
`TELEGRAM_API_ID` and `TELEGRAM_API_HASH`.
Optional settings:

| Variable | Default | Meaning |
| --- | --- | --- |
| `TELEGRAM_SOURCE_CHATS` | `BerlinFlatsBot` | Comma-separated source chat usernames; optional `@` prefix |
| `TELEGRAM_SESSION_PATH` | `.telegram/account.json` | Private local session file for the personal account |
| `OPENAI_REQUEST_TIMEOUT` | `30s` | Positive Go duration, such as `500ms` or `1m` |
| `OPENAI_MAX_RETRIES` | `0` | API retries; zero or greater |
| `OPENAI_MAX_OUTPUT_TOKENS` | `4096` | Output token limit per model response |
| `APARTBOT_MAX_TOOL_CALLS` | `6` | Tool calls per user message, including failed calls |
| `APARTBOT_MAX_MODEL_ROUNDS` | `8` | Model requests per user message |
| `APARTBOT_MAX_CONCURRENT_TURNS` | `4` | Chat turns running at once |
| `APARTBOT_USER_QUEUE_SIZE` | `16` | Waiting messages per user |

Integer limits must be positive, except retries may be zero. Values are trimmed;
empty optional values use defaults. Invalid configuration stops startup.

## Personal Telegram account

The normal `make run` starts both clients in one application. On the first run,
enter your phone number in international format, the login code sent by Telegram,
and your 2FA password if requested. Code and password input is hidden. Login needs
an interactive terminal; do it once before starting the application as a service.
Existing accounts only are supported; the application does not register accounts.

The session survives restarts. With a valid session, startup needs no input.
Keep the API hash and session private: the session grants access to your account.
The default `.telegram/` directory is ignored by Git, uses owner-only permissions,
and stores the session file with mode `0600`. If you change the session path, keep
it outside version control and back it up only in private storage. Run one process
per session. You can revoke access in Telegram under Settings > Devices.

`Telegram account ready` confirms that the personal account is connected.
Both clients remain connected until shutdown. An error in either client stops the
application. Individual source read or database errors retry without stopping the
bot client.

Set `TELEGRAM_SOURCE_CHATS='BerlinFlatsBot,OtherSourceBot'` to select sources.
Each entry is a Telegram username: bots, users, public channels and public
supergroups are supported. Private chats without usernames are not supported yet.
The application never sends commands to source bots or marks messages as read.

On the first run, each source imports its available history. After that it checks
for new messages every 15 seconds, and catches up after downtime. Telegram rate
limits may delay collection. Only incoming regular messages are saved; outgoing
messages and Telegram service events are skipped. Source bot responses that are
not apartment listings are also saved for later classification.

`source_messages` stores text and a JSON snapshot with entities, buttons, grouping
and media metadata; media files are not downloaded. Account and source IDs keep
chats isolated. Duplicate message IDs are ignored. A separate persistent cursor
advances only after all fetched pages have been stored, so a failed import can be
retried safely. Source message edits and deletions are not synchronized yet.
Logs show source IDs and import progress, without message content.

Stop the old application and run `make migrate-up` before starting the updated application. Restart it after
changing the source list. Collection does not send listings to users yet.

## Using the bot

Send apartment requirements in a private text chat. The first message registers
the user, shows an introduction and processes the same text. Known users resume
saved filters and history without another introduction.

All conditions are optional: rental category (`long`: long-term, unfurnished;
`short`: short-term, furnished), rooms, monthly rent in whole euros, Berlin
districts and area in whole square meters. Room and area bounds start at 1; rent
starts at 0. An empty filter has no restrictions.

Ask to activate the filter, review the complete summary, then send a separate
confirmation. Summaries support Russian, German and English, with English for
other languages. Answer `да`/`нет`, `ja`/`nein` or `yes`/`no` in the summary language;
English `yes`/`y` and `no`/`n` work in all three. Changes require a new summary and
confirmation. Editing keeps the previous active filter.

- `/start`: introduce the bot and open or resume a dialogue. Repeated use keeps a
  healthy dialogue and pending confirmation. Introductions are generated by the LLM
  in the Telegram account language, with English when no language is provided.
  Introductions are shared by language and stored in PostgreSQL. Only a missing
  introduction needs a model request. A changed introduction prompt causes a new
  generation on the next request for each language. On cache or generation errors,
  the bot sends a built-in English introduction and retries on the next request.

Groups and channels are ignored. Attachments receive a text-only notice. Replies
use plain text and are split for Telegram's message limit.

## Database and migrations

Compose runs PostgreSQL bound to localhost. Default development connection:
`postgresql://apartbot:apartbot@127.0.0.1:5432/apartbot?sslmode=disable`.
For other local settings, see `POSTGRES_*` in [.env.example](.env.example) and
update `DATABASE_URL` to match. URL-encode special characters in URL credentials.
Database, user and password settings only apply when the data volume is empty.

```sh
make migrate-up       # Apply pending migrations before starting the bot
make migrate-status   # Show migration state
make migrate-down     # Roll back one migration; may delete data
```

All application entities use a UUID `id` primary key. Telegram identifiers remain
external IDs with separate uniqueness constraints. Dialogue messages keep a numeric
`sequence` for history order; UUIDs are not used for sorting.

Migrations use Goose with a PostgreSQL advisory lock. Startup does not apply them.
Only `DATABASE_URL` is needed for migration commands. For binaries, use
`./bin/migrate up`, `status` or `down`. Add a numbered SQL file with Goose Up/Down
sections for schema changes; do not edit migrations applied to a shared database.
Rollback does not restore deleted data.

```sh
docker compose exec postgres sh -c 'exec psql -U "$POSTGRES_USER" -d "$POSTGRES_DB"'
docker compose down
```

Data remain in the `postgres_data` volume after stopping or recreating containers.
`docker compose down -v` deletes that volume and its data.

## Runtime limits and logs

Run one application instance per bot token and personal session, and one writer per user. Long polling needs
outgoing HTTPS access, with no public server. Startup checks PostgreSQL, Telegram
authentication and the absence of an active webhook. Remove an old webhook before
switching to polling.

Messages run in order per user; different users can run in parallel. Queue
overflow drops new input and sends a notice to resend it. Queues, duplicate update
tracking and session state stay in memory. A crash can lose queued input;
delivery is not exactly-once. Workers remain until shutdown.

Filters and history survive restarts. Activation permission requires a new summary
after restart or a failed reply/history write. Telegram 429 responses are retried
with `retry_after` (three attempts total); other send errors are not retried.
Blocked chats require `/start` to resume in the current process.

Logs go to stderr through `slog`, with timestamps and levels. `Telegram bot ready;
starting long polling` means startup checks passed. Runtime errors omit message
text and credentials. Ctrl+C or SIGTERM stops the bot.

## Development checks

Install golangci-lint v2 with support for the Go version in `go.mod`.
`GOLANGCI_LINT` can select a different binary path.

```sh
make check       # Race tests, lint and formatting
make coverage    # Test coverage
make build       # Both binaries
```

Unit tests use stubs and fake HTTP responses; no API credentials are needed.
The two-client lifecycle and personal-account authentication use test doubles.
PostgreSQL integration tests are skipped unless `TEST_DATABASE_URL` is set. Use a
test database with schema creation permissions; tests create and remove their
own temporary schemas.

```sh
TEST_DATABASE_URL='postgresql://apartbot:apartbot@127.0.0.1:5432/apartbot?sslmode=disable' make test-integration
```

See [architecture](docs/architecture.md) for package boundaries and state rules,
and [AGENTS.md](AGENTS.md) for development instructions.
