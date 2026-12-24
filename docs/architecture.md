# Architecture

One process runs two Telegram clients (the bot and the personal account) and
one poller for each web source. If a Telegram client stops with an error, the
whole process stops. A web source that fails only waits and tries again.

```text
source chats ─▶ telegramaccount ─┐
web sources  ─▶ websource poller ─┴▶ parser ─▶ matching ─▶ notifications ─▶ telegrambot ─▶ users
                                                 ▲
users ─▶ telegrambot ─▶ chat session ─▶ OpenAI ──┘ (filters)
```

## Packages

| Package | Responsibility |
| --- | --- |
| `cmd/apartbot` | Bot binary: flags, logs, shutdown |
| `cmd/migrate` | Migration binary |
| `migrations` | Embedded SQL migrations (Goose) |
| `internal/app` | Reads the configuration and connects all parts |
| `internal/domain` | Entities, validation and matching. No I/O |
| `internal/service` | Use cases: dialogue, parsing, matching, delivery, translations |
| `internal/repository` | PostgreSQL access with pgx |
| `internal/adapters/openai` | Responses API client, prompts and tool schemas |
| `internal/adapters/telegrambot` | Long polling, user workers and the message sender |
| `internal/adapters/telegramaccount` | Personal account login and source readers |
| `internal/adapters/berlinflats` | Parser for `@BerlinFlatsBot` messages |
| `internal/websource` | Shared poller for web sources: interval, backoff, alerts, seen offers |
| `internal/adapters/stadtundland` | Client and parser for the Stadt und Land search API |
| `internal/adapters/covivio` | Client and parser for the Covivio object search |
| `internal/adapters/vonoviaapi` | Client and parser for the search API that Vonovia and Deutsche Wohnen share |
| `internal/adapters/vonovia`, `internal/adapters/deutschewohnen` | The two sources on top of `vonoviaapi` |
| `internal/adapters/inberlinwohnen` | Client and parser for the inberlinwohnen.de flat finder |
| `internal/adapters/gewobag` | Client and parser for the Gewobag flat search |
| `internal/adapters/howoge` | Client and parser for the HOWOGE flat search |
| `internal/adapters/berlinovo` | Client and parser for the berlinovo apartment list |
| `internal/adapters/degewo` | Client and parser for the degewo flat search |
| `internal/adapters/gesobau` | Client and parser for the GESOBAU flat search |
| `internal/adapters/wbm` | Client and parser for the WBM flat search |
| `internal/observability` | Sentry setup and data cleaning |
| `tools/postalcodes` | Generator of the postal code table |

Rules:

- `domain` depends only on the UUID package.
- A web source package imports only `domain`: never the poller and never
  another source. The one exception is the shared client `vonoviaapi`, which
  the Vonovia and Deutsche Wohnen sources import; it imports only `domain`.
- A package defines the interfaces it uses. Only `app` knows the concrete types.
- [architecture_test.go](../internal/architecture_test.go) checks the imports.
- See [AGENTS.md](../AGENTS.md) for code style.

## Data

PostgreSQL stores users, filters, dialogue history, source messages, listings,
notifications, translations and daily AI usage counters. Every table has a UUID `id` that the application
creates. Natural keys are unique constraints.

Localities follow the [Berlin district directory](https://www.berlin.de/sen/wohnen/_assets/service/strassenverzeichnis-zum-mietspiegel-2024.pdf).
A filter uses Ortsteile only. A whole Bezirk is not a filter value.

Each user has an **editable** filter and an **active** filter. The dialogue
changes only the editable filter. Matching uses only the active filter.

Some state lives only in memory: user message queues, activation permissions
and duplicate checks. A restart clears it, but saved data stays.

## Filter dialogue

The model works with four tools: `read_filter`, `save_filter`,
`prepare_activation` and `activate_filter`.

The model cannot activate a filter alone. The bot must first send the summary
to the user, and the user must confirm it in a separate message. Go code checks
all limits and values. The prompts only guide the wording.

Requests to OpenAI do not store responses and do not use parallel tool calls.
Introduction texts are cached by language.

Before each model turn, `ChatSession` asks `DailyLimiter` to count the message.
The order is: yes/no confirmation, limit check, save the message, model turn.
A refused message is not saved, so the model never sees it. The counters live in
`ai_daily_usage` (all users) and `ai_user_daily_usage` (one user), with one row
per day. One transaction locks both rows, so parallel messages cannot pass a
limit. If the database fails during the check, the bot does not call the model.

## Source pipeline

1. The personal account reads new messages and saves them. A cursor for each
   chat makes sure that a message is read only once.
2. The parser returns a listing, "not a listing" or a review error.
3. Matching compares the listing with all active filters and saves pending
   notifications in one transaction.

## Web sources

A web source implements `websource.Fetcher`: `Fetch` returns all current
offers, each with a key and its raw JSON. The poller checks every source every
five minutes (± 30 seconds) in its own goroutine:

1. Fetch all offers. Paging is inside the source.
2. Save each offer whose key the bot has not seen (`source_keys`) as a source
   message with account ID 0, and mark all keys as seen.
3. Run the normal source pipeline. If it fails, try again every minute while
   the offers are fresh.

So the first check sends all current offers and later checks only new ones.
A restart does not send offers again. A key that the source has not shown for
one month is deleted.

An offer without a payload is not saved. The poller only keeps its key if it
already knows it. Vonovia and Deutsche Wohnen use this when they cannot read the
page of a flat, because only that page has the Warmmiete. The bot then tries the
page again at the next check. The client keeps the Warmmiete in memory, so it
reads each page once per process, one page per second. A page that fails three
checks in a row is logged as an error once.

The degewo client also reads the page of each flat once per process, because
only that page has the postal code. It skips flats outside Berlin. It opens the
flat by its number, the same link that inberlinwohnen.de uses, so a user does not
get the flat twice. If that link shows an old, deactivated offer, the client uses
the link from the degewo list instead. After another failure it tries again at the
next check. If degewo refuses a request (403 or 429), the whole check fails and
the next one waits longer.

A fetcher may return only part of the list. The poller marks only the returned
keys as seen and leaves the others alone. The inberlinwohnen.de client uses this:
it reads all pages on its first check and then once an hour, and only the first
three pages (the newest 30 flats) otherwise. The Gewobag client does the same
with only the first page (the newest 20 flats). The clients decide this
themselves; the poller does not know about pages.

Sites can report a higher total than their pages return. The Vonovia, Deutsche
Wohnen and Stadt und Land clients then keep the flats they read and log the
warning `web source list is incomplete`. Only an empty first page with a
positive total fails as `short_page`.

After a failed check the next one waits 10, then 20 minutes. The first failure
of a series and then one failure per hour go to Sentry with a short reason such
as `timeout`, `http_503` or `short_page`. A good check after failures is logged
as recovery.

To add a source:

1. Create `internal/adapters/<source>` with a `Fetcher` and a `service.ListingParser`.
2. Add an entry to `webSources` in [web_sources.go](../internal/app/web_sources.go).
3. Add the name that users see to `webSourceNames` in [source_name.go](../internal/domain/source_name.go).
4. Add the package to [architecture_test.go](../internal/architecture_test.go).
5. Add `<SOURCE>_ENABLED` to the configuration, [configuration.md](configuration.md)
   and [.env.example](../.env.example), and describe the source in [usage.md](usage.md#sources).

Listings get their localities from the address: an Ortsteil named in it wins,
otherwise the postal code table (see [development](development.md#postal-code-table)).

## Delivery

Four workers send notifications. A worker takes one waiting notification and
holds it for 30 seconds. One user gets one notification at a time, so a long
queue of one user does not stop the others. Before sending, the worker checks
again that the listing, the user and the filter are still valid.
A shared sender respects Telegram rate limits for all chats.

Notification states: `pending`, `sending`, `sent`, `expired`, `cancelled`, `failed`.
Expired and failed notifications are logged with their number and reason: the
first loss and then one loss per hour as an error.

## Error monitoring

Sentry is optional. A panic is sent to Sentry and then stops the process. There
are two exceptions: a panic in a website check counts as a failed check, and a
panic in a parser sends only that message to review.

Before sending, the bot builds a new event only from known safe data: event name,
source name, short reason, build data and code location. All other data is removed.
`domain`, `service` and `repository` do not depend on Sentry.
