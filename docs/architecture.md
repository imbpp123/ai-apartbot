# Architecture

One process runs two Telegram clients: the bot and the personal account.
If one of them stops with an error, the other stops too.

```text
source chats ─▶ telegramaccount ─▶ parser ─▶ matching ─▶ notifications ─▶ telegrambot ─▶ users
                                                 ▲
users ─▶ telegrambot ─▶ chat session ─▶ OpenAI ──┘ (filters)
```

## Packages

| Package | Responsibility |
| --- | --- |
| `cmd/apartbot` | Bot binary: flags, logs, shutdown |
| `cmd/migrate` | Migration binary |
| `migrations` | Embedded SQL migrations (Goose) |
| `internal/app` | Configuration and wiring of all parts |
| `internal/domain` | Entities, validation and matching. No I/O |
| `internal/service` | Use cases: dialogue, parsing, matching, delivery, translations |
| `internal/repository` | PostgreSQL access with pgx |
| `internal/adapters/openai` | Responses API client, prompts and tool schemas |
| `internal/adapters/telegrambot` | Long polling, user workers and the message sender |
| `internal/adapters/telegramaccount` | Personal account login and source readers |
| `internal/adapters/berlinflats` | Parser for `@BerlinFlatsBot` messages |
| `internal/observability` | Sentry setup and data cleaning |

Rules:

- `domain` depends only on the UUID package.
- A package defines the interfaces it uses. Only `app` knows the concrete types.
- [architecture_test.go](../internal/architecture_test.go) checks the imports.
- See [AGENTS.md](../AGENTS.md) for code style.

## Data

PostgreSQL stores users, filters, dialogue history, source messages, listings,
notifications and translations. Every table has a UUID `id` that the application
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

## Source pipeline

1. The personal account reads new messages and saves them. A cursor for each
   chat makes sure that a message is read only once.
2. The parser returns a listing, "not a listing" or a review error.
3. Matching compares the listing with all active filters and saves pending
   notifications in one transaction.

## Delivery

A worker takes one pending notification with a 30-second lease. Before sending,
it checks again that the listing, the user and the filter are still valid.
A shared sender respects Telegram rate limits for all chats.

Notification states: `pending`, `sending`, `sent`, `expired`, `cancelled`, `failed`.

## Error monitoring

Sentry is optional. Every goroutine of the application recovers panics, sends
them to Sentry and panics again. Before sending, the bot builds a new event from
an allowlist: event name, build data and code location. All other data is removed.
`domain`, `service` and `repository` do not depend on Sentry.
