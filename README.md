# Apartbot

A Go Telegram bot that saves and activates apartment search filters for Berlin
using OpenAI and PostgreSQL. One process runs two Telegram clients: the bot for
user dialogues and a personal MTProto account that collects source chat messages.
BerlinFlatsBot messages are parsed and matched against active filters by code.
Ready notifications are saved in PostgreSQL and sent through the bot after a
second freshness and filter check.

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
./bin/apartbot --version
./bin/migrate --version
```

`make build VERSION=v1.2.3` sets the version in both binaries. `COMMIT` defaults to
the current Git commit and can be supplied by CI. Direct `go run` uses version
`dev` and commit `unknown`. The bot logs both values at startup. Help and version
commands work without credentials or network access.

Binaries use process environment and do not load `.env`. `apartbot` and
`apartbot telegram` start the same bot. Help works without credentials. The prompt,
tool schemas and SQL migrations are embedded; rebuild after changing them.

## Production image and releases

See [server preparation](docs/server-setup.md) for the database, private settings
and server directory setup.

Build the Linux amd64 image for oneapp:

```sh
make image VERSION=v1.2.3 IMAGE=wohnzilla:v1.2.3
docker run --rm wohnzilla:v1.2.3 --version
docker run --rm --entrypoint /usr/local/bin/migrate wohnzilla:v1.2.3 --version
```

The build takes the Go version from [go.mod](go.mod). `PLATFORM` can select another
Linux architecture. Both binaries use the same version and commit. The
[Dockerfile](Dockerfile) uses a non-root static runtime with CA certificates and
timezone data. The [build context](.dockerignore) includes only source and build
files; local environment files, sessions and Git metadata are excluded.

Publishing a stable GitHub Release with a `vX.Y.Z` tag starts the
[release image workflow](.github/workflows/release.yml). Prereleases are skipped;
invalid stable tags fail validation. The workflow checks the exact release
commit through CI, builds and checks the image, then publishes
`ghcr.io/imbpp123/wohnzilla:vX.Y.Z` and a `sha-<commit>` tag. The run summary records
the image digest reference. Use that digest for deployment; tags alone are not
immutable. After publishing, the release workflow deploys that exact digest through
the project runner. See [release deployment](docs/deployment.md) for runner setup,
failure handling and rollback. Manual workflow dispatch runs diagnostics only.

[Production Compose](compose.production.yaml) runs only the application, using
the existing server PostgreSQL. It uses Linux host networking so a database bound
to `127.0.0.1` remains reachable. No application port is published. The filesystem
is read-only except for temporary storage and the mounted Telegram session.

Prepare the server before using these commands. The environment file must contain
all application settings and a production `DATABASE_URL`. Keep it private. The
session directory must already exist and be writable by UID/GID `65532:65532`;
use owner-only permissions. Compose does not create a missing host directory.
The container sets `TELEGRAM_SESSION_PATH` to the mounted path. Other application
settings, including the optional acceptance channel, come from the environment
file. Use a separate session from a local test instance.

```sh
export WOHNZILLA_IMAGE='ghcr.io/imbpp123/wohnzilla@sha256:<digest>'
export WOHNZILLA_ENV_FILE='/etc/wohnzilla/production.env'
export WOHNZILLA_SESSION_DIR='/srv/wohnzilla/telegram'

docker compose -f compose.production.yaml config --quiet
docker compose -f compose.production.yaml run --rm --no-deps --entrypoint /usr/local/bin/migrate application up
docker compose -f compose.production.yaml up -d
```

Stop the previous instance before migrations. Migrations are not run at bot
startup. For the first personal-account login, run the application interactively
with `docker compose -f compose.production.yaml run --rm --no-deps application`
before starting the service. Run one process per bot token and session. The
session directory survives container replacement. Container logs rotate at 10 MB
with three files. Server setup and automatic deployment are separate steps.

## Configuration

Required: `OPENAI_API_KEY`, `OPENAI_MODEL`, `TELEGRAM_BOT_TOKEN`, `DATABASE_URL`,
`TELEGRAM_API_ID` and `TELEGRAM_API_HASH`.
Optional settings:

| Variable | Default | Meaning |
| --- | --- | --- |
| `TELEGRAM_SOURCE_CHATS` | `BerlinFlatsBot` | Comma-separated source chat usernames; optional `@` prefix |
| `TELEGRAM_ACCEPTANCE_CHAT` | unset | Optional private acceptance channel invite; reports go only to the personal account |
| `TELEGRAM_SESSION_PATH` | `.telegram/account.json` | Private local session file for the personal account |
| `OPENAI_REQUEST_TIMEOUT` | `30s` | Positive Go duration, such as `500ms` or `1m` |
| `OPENAI_MAX_RETRIES` | `0` | API retries; zero or greater |
| `OPENAI_MAX_OUTPUT_TOKENS` | `4096` | Output token limit per model response |
| `APARTBOT_MAX_TOOL_CALLS` | `6` | Tool calls per user message, including failed calls |
| `APARTBOT_MAX_MODEL_ROUNDS` | `8` | Model requests per user message |
| `APARTBOT_MAX_CONCURRENT_TURNS` | `4` | Chat turns running at once |
| `APARTBOT_USER_QUEUE_SIZE` | `16` | Waiting messages per user |
| `SENTRY_DSN` | unset | Optional error monitoring; empty disables it |
| `SENTRY_ENVIRONMENT` | `development` | `development`, `staging`, `production` or `verification`; checked when monitoring is enabled |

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
supergroups are supported. Private chats without usernames are supported only through the dedicated
acceptance-channel setting below.
The application never sends commands to source bots or marks messages as read.

On every run, each source reads only messages sent within the last five minutes,
including the first connection. It checks for new messages every 15 seconds and
stops history pagination when it reaches older messages. Outgoing messages,
service events and stale messages can advance the persistent cursor without
being saved. A restart never imports the full history. After downtime, messages
that are already older than five minutes are deliberately skipped.

Only fresh incoming regular messages are saved. Known bot controls and welcome
messages are recorded as `ignored`; unknown texts still need manual review.
`source_messages` keeps text and a JSON snapshot with entities, buttons, grouping
and media metadata; media files are not downloaded. Account and source IDs keep
chats isolated, and duplicate message IDs are ignored.

Source history is retained for one calendar month. Each source sync removes its
older raw messages; linked listings, parse results and notifications are deleted with them.
Users, filters, dialogue history and source cursors are not removed. Retention
uses the message send time, not the time it was imported. Source message edits
and deletions in Telegram are not synchronized yet. Logs omit message content.

Stop the old application and run `make migrate-up` before starting the updated application. Restart it after
changing the source list. Fresh matching listings are delivered by the bot.

## Private acceptance channel

Set `TELEGRAM_ACCEPTANCE_CHAT` to the private channel's `https://t.me/+...` invite
in your local `.env`, then apply migrations and restart the application. Do not
commit the invite. The personal account must already be a member of that channel
and must have started the bot. The bot does not need to join the channel. The
application checks membership; it never joins a channel automatically.

Copy or forward a BerlinFlatsBot listing into the channel. Each new channel post
is a separate test, including repeated copies of the same property URL. Own posts
are accepted in this source only. Processing uses the new post's send time, so a
fresh copy of an old original message can be tested within the usual five-minute
window. Edits and older channel history are not replayed.

Only the source account's active filter is checked. Other subscribers never
receive acceptance posts. The bot sends that account a report in Russian, headed
`Приёмочный тест`, with `matched`, `not_matched`, `insufficient_data`, `parse_error`
or `ignored`, and a reason. A missing or invalid active filter also produces a
report, so silence is not used to represent rejection. Matching reports include
the parsed listing and its paywall/exchange warnings. Before delivery, the report
is refreshed against the current filter and parse state.

Reports use the same persistent queue, retries, sender and expiry as normal
notifications. They are stored with `kind = 'acceptance'` and a source message UUID;
normal URL deduplication remains separate. The channel cannot also be configured
as a normal source. The bot never writes to the acceptance channel.

Apartment area is not used in matching and is not shown in reports. Stored area
values and old area restrictions are retained in the database for future use.
To inspect tests and distinguish their result from delivery state:

```sql
SELECT m.message_id, n.acceptance_status, n.acceptance_reason, n.status, n.last_error_code
FROM listing_notifications n JOIN source_messages m ON m.id = n.source_message_id
WHERE n.kind = 'acceptance'
ORDER BY m.sent_at DESC;
```

Rolling back the acceptance migration deletes its reports, preserving normal
notifications. Source retention also deletes linked reports after one calendar
month.

## Listing parsing and review

`BerlinFlatsBot` has a separate deterministic parser. It reads rental period,
room count, price in whole euros, the reported address, provider listing ID and
URL, and the paywall notice. ImmobilienScout24 expose URLs and Living in Berlin
rental listing URLs are supported. External IDs are scoped by the provider URL. Historical messages without a period after `Berlin` are
supported. `Tauschwohnung` is stored as `exchange_required`, so exchange offers
remain distinct from regular rentals. Rooms keep half-room values such as `3.5`.
Prices keep the source value; the parser does not assume warm or cold rent.
The address is kept as reported. Known locality names in comma-separated address
parts are also mapped to Berlin districts for matching; unknown or conflicting
names leave the district unknown. Street names are not used to guess a district.
Area is optional: it is read from a matching link preview (`qm` or `m²`), and stays
unknown when no matching preview is available. When the matching preview also
contains a room count, it must agree with the message text; a conflict goes to
manual review without selecting either value. Generic provider marketing text is
not used as apartment data. No property page is fetched.

A source-specific sanity check accepts 0.5–20 rooms in steps of 0.5. This is an
explicit assumption about apartment messages, not a correction rule. For example,
`75 rooms` is saved for review, never changed to an area or another room count.
Unknown templates, invalid required fields and ambiguous preview data also need
review. Parsing has no LLM fallback.

The processor reads only source messages that are at most five minutes old.
It rechecks age immediately before parsing, so a message can expire while waiting.
Retained older messages are history, not a backlog for automatic processing. `listings` stores parsed
fields; `listing_parse_results` stores the parser version, status and review
reason, linked to the original message UUID. Both have stable UUID identities,
generated in application code before saving. Missing IDs are rejected.
Results and listings are saved atomically. Known service messages have status
`ignored` and produce no review warning. Unknown announcements and unsupported
listing providers still go to `review`. Reviews are not retried every cycle;
other messages continue processing. Sources without a registered parser keep
collecting raw messages without using the BerlinFlatsBot parser.

Inspect failed messages with:

```sql
SELECT p.id, p.source_message_id, p.parser, p.reason_code, p.reason, m.text
FROM listing_parse_results p
JOIN source_messages m ON m.id = p.source_message_id
WHERE p.status = 'review'
ORDER BY p.processed_at;
```

Parser changes and explicit retries also obey the five-minute age limit. A new
parser version rechecks only still-fresh messages; it never replays old history.
Apply migrations and restart the application after updating it.
To retry one result with the current parser, run this in PostgreSQL with the real
result UUID, then leave the application running:

```sql
UPDATE listing_parse_results SET status = 'pending'
WHERE id = '<result UUID>' AND source_message_id IN (
    SELECT id FROM source_messages WHERE sent_at >= now() - interval '5 minutes'
);
```

Original source text is never edited and is deleted when monthly retention expires. A successful listing from an older parser
can remain as audit data after a newer parser marks it for review; only rows with
current parse status `parsed` may be used for future matching. Parsed listings are matched against active filters as described below.
The delivery worker rechecks pending notifications before sending them.

## Matching and ready notifications

After each source parsing cycle, the application matches fresh `parsed` listings
against active filters. Editable filters are not used. A missing active filter is
not a subscription; an active empty filter accepts every valid listing.

All specified conditions must pass. Rental category must agree, and a listing's
normalized district must be one of the selected districts. Rooms and price
use half-open ranges: **minimum included, maximum excluded**. For example, rooms
`[2, 3)` accepts 2 and 2.5, but not 3. Fractional values are not rounded. A missing
bound is unrestricted on that side. Area restrictions are disabled, including
old stored ranges and their validation. An unknown district still blocks a match
when the filter selects districts. Other conditions remain required. Paywall and
exchange offers are not excluded by hidden conditions; their notifications show explicit warnings.

New room and price ranges with equal or reversed bounds are rejected. Existing
filters with such ranges are preserved, skipped with a warning during matching, and need to be
edited and confirmed again. To find equal bounds before enabling matching:

```sql
SELECT id, user_id, state FROM filters
WHERE rooms_min = rooms_max OR price_min = price_max;
```

Matching checks source age again while preparing notifications. A batch reads up
to 100 listings and pages active filters in groups of 100. Notifications and the
completion marker are saved atomically; no-match batches are also marked complete.
Failures retry on later source cycles within the five-minute window. Activating
a filter does not replay already processed history.

`listing_notifications` stores one notification per user and normalized
listing URL, with an application-generated UUID, Telegram recipient, complete
plain-text message and active filter snapshot. Messages use the last confirmed
filter's language (`ru`, `de`, or `en`); old filters default to English. A
notification expires five minutes after the source message's send time. Notification
records are retained as history until their source is pruned after one calendar
month; expiry alone does not delete them. Inspect ready messages with:

```sql
SELECT id, user_id, listing_id, text, created_at, expires_at
FROM listing_notifications
WHERE status = 'pending' AND expires_at > now() AND next_attempt_at <= now()
ORDER BY expires_at, created_at;
```

## Notification delivery

After the bot passes its Telegram startup checks, one delivery worker reads
PostgreSQL roughly once a second. It claims one due notification at a time,
ordered by expiry and creation time. Claims last 30 seconds and use a new UUID
for each owner. An expired claim can be recovered after restart. Pending rows
whose deadline or three-attempt budget has passed are finalized without sending.

After waiting for the shared sender, the worker reads the current listing,
parse status, recipient and active filter again. Removed subscriptions, invalid
filters, non-matching listings, changed URLs and non-`parsed` results cancel the
notification. Missing required data also cancels it. Source age and the stored
expiry are both checked; retries never extend the five-minute window. If the
listing still matches, its text and filter snapshot are refreshed using the
current confirmation language. Filter changes after this last check cannot
recall a request that is already in flight.

Each listing is sent as one plain-text message. An oversized address is shortened
without cutting the provider URL or warnings; if these fields alone do not fit,
the notification fails. Notifications and dialogue replies share the sender's
rate limit and per-chat serialization. A request has a 10-second timeout and is
also bounded by notification expiry and its claim deadline. Database locks are
released before contacting Telegram.

Delivery statuses are `pending`, `sending`, `sent`, `expired`, `cancelled` and
`failed`. `sent` means Telegram acknowledged the message, not that the user read
it. The row records attempts, next retry time, safe error code, send time and
Telegram message ID. Network and server errors retry after 2 then 10 seconds,
with at most three attempts. A `429` uses at least Telegram's `retry_after` and
sets a shared sender cooldown. A retry scheduled beyond expiry closes the row as
`expired`. Other invalid requests fail without retry. An invalid bot token stops
the application. An error for one recipient does not disable other recipients.

A forbidden response persists the recipient's blocked state in PostgreSQL.
Sending stays disabled until `/start` registers the existing user again. That
registration advances a recipient epoch, so a late forbidden response from an
older request cannot block the resumed user again. Filters are preserved.

After Telegram confirms a send, a database failure retries only saving that
result, not the request. Shutdown allows up to five seconds for a final result
write. A lost response or crash before recording success can still cause a
duplicate after recovery; delivery is not exactly-once. Repeated source messages
still share one notification per user and normalized URL. Terminal rows are
retained with their source history for one calendar month.

Inspect delivery state with:

```sql
SELECT id, user_id, status, attempts, next_attempt_at, last_error_code,
       sent_at, telegram_message_id
FROM listing_notifications
ORDER BY created_at DESC;
```

Apply migrations before starting this version. Rolling back the delivery
migration resets notification statuses to `pending`; re-enabling delivery while
those rows are still fresh can resend a previously sent message.

## Using the bot

Send apartment requirements in a private text chat. The first message registers
the user, shows an introduction and processes the same text. Known users resume
saved filters and history without another introduction.

All conditions are optional: rental category (`long`: long-term, unfurnished;
`short`: short-term, furnished), rooms, monthly rent in whole euros, Berlin
districts. Room bounds start at 1; rent starts at 0. Apartment area is not offered
in dialogue, filter summaries or notifications; saved area restrictions are ignored.
All numeric ranges include their minimum and exclude their maximum;
equal bounds are invalid. An empty filter has no restrictions.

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
after restart or a failed reply/history write. Dialogue replies retry Telegram 429 responses
with `retry_after` (three attempts total); other dialogue send errors are not retried.
Notification retries are stored in PostgreSQL as described above.
Blocked chats require `/start` to resume; the blocked state survives restarts.

Logs go to stderr through `slog`, with timestamps and levels. `Telegram bot ready;
starting long polling` means startup checks passed. Runtime errors omit message
text and credentials. Ctrl+C or SIGTERM stops the bot.

## Sentry error monitoring

Set `SENTRY_DSN` from the `wohnzilla` project in the `botskynet` organization and
set `SENTRY_ENVIRONMENT=production` in the server environment file. Keep the DSN
outside Git. Empty DSN disables monitoring. Invalid explicit monitoring settings
stop startup with a safe configuration error. Help and version bypass monitoring.

The bot sends error-level logs and panics from application-owned goroutines and
transport callbacks. Info and warning logs stay local. The release name is
`wohnzilla@<build version>`, with the build commit in a separate tag. Shutdown and
panic delivery wait up to five seconds for sending. Normal sends use the SDK queue;
delivery cannot be guaranteed if Sentry or the network is unavailable.

Events contain a fixed operation name and source file, function and line. They
exclude raw error and panic values, messages, chat/user identifiers, arbitrary log
fields, requests, breadcrumbs, attachments, local variables and absolute paths.
This keeps private data out of telemetry; use local logs for additional diagnostic
details. AI tracing, conversation capture and general log export are not enabled.
Panics remain fatal. Recovery cannot intercept dependency-owned goroutines without
a boundary, runtime fatal errors or forced process kills.

For a safe end-to-end check, run the built image with only the Sentry settings and
`SENTRY_ENVIRONMENT=verification`. Its missing Telegram configuration produces a
`configuration failed` event through normal startup, then exits with code 1. It
does not start Telegram or OpenAI clients. Use a separate build version for this
check. CI unit tests use an in-memory transport and do not send real events.
Production event and deployment registration checks happen during the first deploy.

## Development checks

[GitHub Actions CI](.github/workflows/ci.yml) runs on pull requests to `main` and
pushes to `main`. GitHub-hosted runners check formatting, run `go vet`, race tests
and golangci-lint, build both binaries and check their help and version commands.
Release-tag tests cover valid tags and rejected input. An image job builds Linux
amd64 and checks both container entry points and production Compose. A separate
job runs PostgreSQL integration tests, including migrations from an empty schema,
against a temporary PostgreSQL service. CI does not use production credentials or
deploy the application. Action commits and the CI lint version are pinned in the
workflow.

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
