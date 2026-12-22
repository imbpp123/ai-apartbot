# Configuration

The bot reads its settings from environment variables.
[.env.example](../.env.example) lists all of them.

`make run` and `make migrate-*` load `.env` as a shell file, so quote values
with spaces or special characters. The binaries do not read `.env` themselves.

## Required

| Variable | Meaning |
| --- | --- |
| `TELEGRAM_BOT_TOKEN` | Bot token from `@BotFather` |
| `TELEGRAM_API_ID`, `TELEGRAM_API_HASH` | Personal account credentials from [my.telegram.org/apps](https://my.telegram.org/apps) |
| `OPENAI_API_KEY` | OpenAI API key |
| `OPENAI_MODEL` | Model name. It must support the Responses API with function tools |
| `DATABASE_URL` | PostgreSQL connection string |

## Optional

| Variable | Default | Meaning |
| --- | --- | --- |
| `TELEGRAM_SOURCE_CHATS` | `BerlinFlatsBot` | Source chat usernames, separated by commas |
| `TELEGRAM_ACCEPTANCE_CHAT` | empty | Private channel invite for manual tests, see [usage](usage.md#acceptance-channel) |
| `TELEGRAM_SESSION_PATH` | `.telegram/account.json` | Session file of the personal account |
| `OPENAI_REQUEST_TIMEOUT` | `30s` | Timeout of one model request |
| `OPENAI_MAX_RETRIES` | `0` | Retries of a failed model request |
| `OPENAI_MAX_OUTPUT_TOKENS` | `4096` | Output token limit of one model reply |
| `APARTBOT_MAX_TOOL_CALLS` | `6` | Tool calls for one user message |
| `APARTBOT_MAX_MODEL_ROUNDS` | `8` | Model requests for one user message |
| `APARTBOT_MAX_CONCURRENT_TURNS` | `4` | User messages processed at the same time |
| `APARTBOT_USER_QUEUE_SIZE` | `16` | Waiting messages for one user |
| `APARTBOT_DAILY_MESSAGE_LIMIT` | `20` | Messages to the model for one user per day, see [usage](usage.md#daily-limits) |
| `APARTBOT_GLOBAL_DAILY_MESSAGE_LIMIT` | `300` | Messages to the model for all users together per day |
| `APARTBOT_ADMIN_TELEGRAM_IDS` | empty | Telegram user IDs without limits, separated by commas |
| `STADTUNDLAND_ENABLED` | `true` | `true` or `false`: poll the Stadt und Land apartment search |
| `COVIVIO_ENABLED` | `true` | `true` or `false`: poll the Covivio object search |
| `VONOVIA_ENABLED` | `true` | `true` or `false`: poll the Vonovia flat search |
| `DEUTSCHEWOHNEN_ENABLED` | `true` | `true` or `false`: poll the Deutsche Wohnen flat search |
| `INBERLINWOHNEN_ENABLED` | `true` | `true` or `false`: poll the inberlinwohnen.de flat finder |
| `SENTRY_DSN` | empty | Sentry project DSN. Empty turns Sentry off |
| `SENTRY_ENVIRONMENT` | `development` | `development`, `staging`, `production` or `verification` |

The bot trims all values. An empty optional value uses the default.
The bot does not start if a value is not valid.

Set `APARTBOT_ADMIN_TELEGRAM_IDS` only in the env file on the server. Do not
put real IDs into the code, the docs or `.env.example`.

## Telegram account and session

The bot uses two Telegram clients:

- the **bot** talks to users;
- a **personal account** reads the source chats.

On the first start the personal account logs in through the terminal. It asks
for the phone number, the login code and the 2FA password, if you have one.
After that the session is saved in `TELEGRAM_SESSION_PATH`.

The session file gives full access to the account. Keep it private and never
commit it. Use only one running process for each session and each bot token.
You can end the session in Telegram under Settings > Devices.

## Logs and Sentry

The bot writes logs to stderr. Two lines show that it is ready:

- `Telegram bot ready; starting long polling`
- `Telegram account ready`

Logs do not contain message texts or credentials.

If reading a source chat fails, the log shows a short `reason`, for example
the Telegram error `AUTH_KEY_UNREGISTERED`. After a failure the bot waits
longer before each new try: 15 s, 30 s, 1 min, then 2 min until a sync works
again. The first two failures log a warning. The third failure in a row (about
45 seconds after the first) logs one error `source sync keeps failing`, and then
one more error per hour until `source sync recovered`. With Sentry this creates
an issue, so you can set an alert for it.

A source can also stop without a failure. Then the bot logs one of these errors:

| Error | Meaning |
| --- | --- |
| `source subscription was deactivated` | `@BerlinFlatsBot` stopped sending. Send `/search` to it from the personal account |
| `source gave no listings for a day` | A Telegram source had no readable listing for 24 hours |
| `source listings cannot be read` | The parser could not read 10 messages in a row. The format has probably changed |
| `web source lists no offers` | A website answered, but its list was empty for 24 hours |

If an OpenAI request fails, the bot logs the error `OpenAI request failed` with
the OpenAI error code as `reason`, for example `expired_secret_key` or
`insufficient_quota`. The user sees "Wohnzilla is temporarily unavailable".

When the global daily limit is reached, the bot logs one error
`global daily message limit reached` per day, so Sentry creates an issue. When a
user reaches their own limit, the bot logs one warning `daily message limit
reached` per user and day, with the internal user UUID only.

When `SENTRY_DSN` is set, the bot sends errors, panics and INFO+ logs to Sentry.
Before sending, it removes user data, chat IDs, raw error texts and local
variables. Only known event names, code locations, the short `reason` and the
name of the source, for example `covivio`, are sent. Each source gets its own issue.
