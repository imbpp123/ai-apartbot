# Operations

This guide is for the person who runs the bot on a server. It uses the Docker
image from the [releases](development.md#docker-image). In the examples `vX.Y.Z`
is the version, `prod.env` holds the [settings](configuration.md) and `session`
is the directory with the Telegram session.

Docker does not remove quotes in an `--env-file`, so write values without them.
`--network host` lets the container reach PostgreSQL on `127.0.0.1`.

## First start

Create the session directory and give it to user `65532`, who runs the bot.
Otherwise Docker creates it as root, and the bot cannot save the session.

```sh
mkdir -m 700 session
sudo chown 65532:65532 session
```

Create the tables, then log in to the personal account in the terminal:

```sh
docker run --rm --network host --env-file prod.env --entrypoint /usr/local/bin/migrate ghcr.io/imbpp123/wohnzilla:vX.Y.Z up
docker run -it --rm --network host --env-file prod.env -v "$PWD/session:/var/lib/wohnzilla/telegram" ghcr.io/imbpp123/wohnzilla:vX.Y.Z
```

When the log shows `Telegram account ready`, stop the bot with Ctrl+C and start
it in the background. It then starts again after a crash or a reboot:

```sh
docker run -d --name wohnzilla --restart unless-stopped --network host --env-file prod.env -v "$PWD/session:/var/lib/wohnzilla/telegram" ghcr.io/imbpp123/wohnzilla:vX.Y.Z
```

Run only one bot process. Two processes with one token or one session break
each other.

## Update

1. Pull the new image.
2. Stop and remove the old container: `docker stop wohnzilla && docker rm wohnzilla`.
3. Make a [backup](#backup).
4. Run `migrate up` with the new image.
5. Start the new version with the `docker run -d` command from above.

If the new version does not work, start the old image again. If the update had
migrations, also restore the backup. Do not use `migrate down` for this: it can
delete data.

## Backup

```sh
pg_dump --format=custom --file=wohnzilla.dump "$DATABASE_URL"
pg_restore --clean --if-exists --no-owner --dbname="$DATABASE_URL" wohnzilla.dump
```

The second command replaces the current data, so stop the bot first. The dump
contains user dialogues. Keep it private. The session directory is not in the
dump. Without it you only have to log in again.

## Common problems

| Problem | What to do |
| --- | --- |
| Log shows `AUTH_KEY_UNREGISTERED` | Telegram ended the session. Stop the bot, delete the session file and log in again as on the first start |
| Session ends again and again | In Telegram, open Settings > Devices and set a longer time for inactive sessions |
| `source sync keeps failing` right after a change of `TELEGRAM_SOURCE_CHATS` | Check the chat username, and check that the personal account can open the chat |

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
| `web source list is incomplete` | HOWOGE answered with fewer flats than it counts, so new flats can be missing |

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
