# Telegram source backoff spec

## Goal
When the Telegram source cannot be read (for example after the account
session is lost), the bot should retry less often and log much less. On
25 Nov – 18 Dec 2026 one lost session wrote about 11,500 warnings a day to
Sentry and helped to use up the shared Sentry log quota.

## In scope (MVP)
- Only the Telegram source reader (`internal/adapters/telegramaccount`).
- A growing delay between retries after a failed sync.
- Fewer log records during a long failure.
- An error alert after 3 failures in a row instead of 20.

## Later
- The same for other loops, for example bot polling
  (`polling failed; waiting for reconnect`) and the web source poller.

## Behavior
- Normal work: a sync every 15 seconds, as now.
- Failed sync: the next try comes after 15 s, then 30 s, 1 min, 2 min. After
  that the delay stays at 2 min. The delay stays below five minutes, because
  source messages are processed only within five minutes after they were sent.
- First successful sync: the delay goes back to 15 seconds and the failure
  count goes back to 0.
- Logs during a failure, per source:
  - failures 1 and 2: `WARN source sync failed; will retry` with `reason`
    and `failures`, as now;
  - failure 3: one `ERROR source sync keeps failing` with `reason`. With
    Sentry this creates the issue (about 1 min 45 s after the first failure);
  - failure 4 and later: no log;
  - recovery: one `INFO source sync recovered` with the failure count.
- A long failure (for example a whole night) writes 3 records, not hundreds.

## Edge cases
- Telegram `FLOOD_WAIT`: the bot still waits at least the time that
  Telegram asks for, as now.
- Shutdown while waiting: the wait stops at once, as now.
- A new failure series after a recovery starts again at 15 s, with two
  warnings and one error.

## Docs to update
- `docs/configuration.md`: the alert comes after 3 failures, not 20
  (about five minutes).

## Open questions
- None.
