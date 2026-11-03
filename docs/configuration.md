# Configuration

The [environment example](../.env.example) lists the supported keys. Application
binaries read process environment; they do not load `.env` themselves. Local Make
commands load the repository `.env` as shell syntax. Quote special characters there.
Production Compose reads its private environment file as literal `KEY=value` lines:
no shell quoting or interpolation, and never source that file in a shell.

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
| `SENTRY_DSN` | unset | Optional error monitoring and log export; empty disables both |
| `SENTRY_ENVIRONMENT` | `development` | `development`, `staging`, `production` or `verification`; checked when monitoring is enabled |

Integer limits must be positive, except retries may be zero. Values are trimmed;
empty optional values use defaults. Invalid configuration stops startup.

## Credentials and Telegram session

Obtain bot credentials from `@BotFather` and personal API credentials from
[Telegram](https://my.telegram.org/apps). The OpenAI model must support Responses
API function tools; there is no fallback model. Keep credentials, private channel
invites and session files outside Git, image layers, logs and Actions artifacts.

The bot token and personal-account session are separate credentials. An existing
account is required; the application does not register Telegram accounts. Its
session file stores account authorization and survives container replacement.
With no valid session, first login needs a terminal, phone, Telegram code and
optional 2FA. Code and password input are hidden. Telegram Settings > Devices can
revoke authorization.

Run only one application per bot token and one client per stored session. Moving
an existing session requires stopping its old client first; see
[session transfer](deployment.md#first-release-session). Local development needs a
separate test bot and independently authorized session. Production API credentials
and the transferred session must not be reused by a parallel local application.

The [server preparation guide](server-setup.md) owns production paths and file
permissions. Preparation requires `SENTRY_DSN`; the application itself can run with
monitoring disabled, as shown above.

Startup checks PostgreSQL, Telegram authentication and the absence of an active
webhook. Remove an old webhook before switching to long polling. The host needs
outgoing Telegram/OpenAI/Sentry access; it does not serve a public HTTP endpoint.

## Logs and Sentry

Logs use `slog` on stderr. `Telegram bot ready; starting long polling` and
`Telegram account ready` confirm the two clients; a failure in either stops the
application. Source-read and storage failures retry independently. Logs omit
source message text and credentials.

Sentry captures application error logs and panics with release
`wohnzilla@<version>`, commit and environment. Events exclude raw errors/panics,
user/chat data, requests, breadcrumbs, locals and source context. Readable source
file/function/line frames remain. Shutdown flush is bounded to five seconds;
delivery depends on network availability. See [architecture](architecture.md#error-monitoring)
for the implementation boundary and [deployment](deployment.md#verification) for
production verification.
With `SENTRY_DSN` set, INFO, WARN and ERROR records also go to Sentry Logs.
DEBUG stays local. Exported records contain approved application event names,
timestamps, levels, release, environment and commit. Unknown event names become
`Application log`; arbitrary attributes, raw errors, message text and user/chat
identifiers are excluded, including context added directly through the SDK.
Local output keeps its existing fields. Logs are batched asynchronously and
flushed during shutdown; network failures or forced termination can lose records.
AI tracing and conversation capture remain disabled; panics remain fatal after capture.
