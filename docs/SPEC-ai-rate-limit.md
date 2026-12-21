# AI daily message limit spec

## Goal
Stop spammers from spending the owner's OpenAI budget. Each user can send a
limited number of messages to the AI per day, and all users together have a
daily cap.

## In scope (MVP)
- A daily limit per user on messages that start a model turn.
- A global daily cap for all users together.
- Admin users without limits.
- A short notice in the user's language when a limit is reached.
- A log line and a Sentry alert.

## Later
- Admin commands to see usage or reset a counter.
- Different limits for different users.

## Settings

| Variable | Default | Meaning |
| --- | --- | --- |
| `APARTBOT_DAILY_MESSAGE_LIMIT` | `20` | Model turns for one user per day |
| `APARTBOT_GLOBAL_DAILY_MESSAGE_LIMIT` | `300` | Model turns for all users together per day |
| `APARTBOT_ADMIN_TELEGRAM_IDS` | empty | Telegram user IDs without limits, separated by commas |

Values must be positive integers. The bot does not start if a value is not
valid. Admin IDs are set only on the server, never in the code or docs.

## Behavior
- What counts: one user message that starts a model turn counts as 1. The
  number of OpenAI requests inside the turn (up to `APARTBOT_MAX_MODEL_ROUNDS`)
  does not matter.
- What does not count: `/start`, other commands, empty messages, and yes/no
  answers to the filter confirmation that the bot handles without the model.
  The cached introduction also does not count.
- When the message counts: when the bot accepts it, before the model request.
  It counts also when OpenAI fails afterwards. This stops error loops.
- The day: a calendar day in Europe/Berlin. Counters reset at 00:00 Berlin
  time.
- Admins: messages from IDs in `APARTBOT_ADMIN_TELEGRAM_IDS` are never limited
  and never counted, also not in the global cap.
- Storage: counters live in PostgreSQL, so a restart does not reset them.
- Listing notifications are not affected by any limit.

### User limit reached
- The first message over the limit that day: the bot answers with a notice and
  does not call the model. Example text in English: "You have reached today's
  message limit. It resets at 00:00 Berlin time. Apartment notifications keep
  coming."
- Later messages the same day: the bot does not answer at all.
- Log: one WARN line per user per day, with the internal user UUID only. No
  name, no Telegram ID and no message text. No Sentry issue.

### Global cap reached
- Each non-admin user gets one notice per day, the first time they write after
  the cap is reached. Example text in English: "The bot is overloaded today.
  Please try again tomorrow. Apartment notifications keep coming." After that
  the bot does not answer this user until the next day.
- Log: one ERROR per day, so Sentry creates an alert.

### Notice language
- The notices are two new keys in the existing translation catalog
  (`internal/service/translations.go`). English, Russian and German texts are
  written in the code. Other languages are translated once by OpenAI and then
  read from the `translations` table, like all other catalog texts.
- Adding keys changes the catalog version. Stored languages are generated
  again once, on first use.
- The language comes from the Telegram `language_code` of the message. If it is
  empty or not valid, the bot uses English.

## Edge cases
- A message arrives at 23:59:59 and is processed after midnight: it counts on
  the day when the bot accepted it.
- Two messages of one user at the same time: the counter increment is atomic in
  the database, so the limit cannot be passed.
- The catalog for a new language cannot be generated (OpenAI fails): the notice
  is sent in English. This OpenAI call does not count against any limit.
- The database is not available when the bot checks the limit: the bot does not
  call the model and answers with the existing error text. This keeps the budget
  safe.
- Both limits are reached: the user gets the user limit notice.
- The limit setting is lowered during the day: the new value applies at once to
  the stored counters.

## Open questions
- None.
