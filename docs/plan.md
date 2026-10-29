# Implementation plan

Console and Telegram bot chats are implemented. See [architecture](architecture.md)
for package boundaries and behavior.

Completed:

- Telegram bot mode using go-telegram/bot and long polling, with token checks,
  context cancellation and per-user bounded queues.
- Shared single-message dialogue logic with the working console input loop.
- Automatic registration on the first message, followed by processing the same
  text without `/start`; lookup and registration errors stop the turn.
- A localized introduction on `/start` and automatic registration, with a search
  example and confirmation steps; the first requirements are still processed.
- Atomic Telegram user registration and UUID reuse, with one Telegram ID for both
  lookup and private message delivery.
- Migration 00005 removes the redundant delivery ID while keeping user data.
- Separate user sessions and activation permission, plain text Unicode chunks,
  bounded duplicate detection and rate-limit retries.
- Telegram CLI/configuration, Make target, unit tests and a PostgreSQL dialogue
  integration test with fake Telegram and OpenAI HTTP responses.

- Goose SQL migrations for users, editable/active filters and message history,
  a standalone migration command, and an optional string Telegram ID on users.
- PostgreSQL repositories for users, filters and history, with context cancellation,
  read errors, atomic filter upserts and application pool lifecycle management.
- Domain not-found errors for user and filter reads, with filter defaults handled
  in the service layer and error matching through `errors.Is`.
- UUID v4 users created and saved in PostgreSQL on console startup.
- Existing users selected with `--user-id`, with saved filters and history.
- User-owned filters and conversation histories, with separate session permission.
- Domain filters, messages, validation and typed partial changes.
- Local store stubs in `_test.go` files; in-memory repositories removed.
- Filter editing, canonical summaries and prepared activation snapshots.
- One-use permission tied to the displayed filter and its revision.
- Tool validation, structured errors and per-turn budgets.
- Embedded prompt.
- OpenAI Responses API adapter with bounded tool rounds.
- Console dialogue, CLI arguments, configuration and signal handling.
- Go sources, tests and build files moved to the project root; Python removed.
- golangci-lint configuration and `make lint` included in `make check`.

## Validation

Run `make check`, `make coverage` and `make build` from the project root.
Unit tests use fake repositories, models and HTTP transports. No credentials,
running database or live API are needed once the Go toolchain and modules have
been downloaded. Tests cover validation, errors,
copy isolation, partial updates, stale permissions, budgets, API mapping, CLI
and dialogue behavior. Architecture tests enforce package dependencies.
`TEST_DATABASE_URL=... make test-integration` also checks the PostgreSQL schema,
repository persistence, nullable fields, ownership, concurrent upserts and a full
application dialogue with a fake model in temporary schemas.
They also check session resumption, rejection of missing users, and fresh
activation permission after restart.

## Telegram limits

Run one bot instance and one writer per user. Queues, duplicate IDs and session
permission are held in memory. Queued updates can be lost on a crash after the SDK
confirms them. Durable inbox/outbox delivery and multiple bot replicas are not
implemented. Personal account login and channel reading remain out of scope.
