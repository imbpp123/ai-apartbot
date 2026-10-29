# Implementation plan

The Go console application is implemented. See [architecture](architecture.md)
for package boundaries and behavior.

Completed:

- Goose SQL migrations for users, editable/active filters and message history,
  a standalone migration command, and an optional string Telegram ID on users.
- UUID v4 users created on console startup, with an in-memory user repository.
- User-owned filters and conversation histories, with separate session permission.
- Domain filters, messages, validation and typed partial changes.
- In-memory repositories with independent copies.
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
Tests use fake models and HTTP transports. No credentials or live API are needed
once the Go toolchain and modules are downloaded. Tests cover validation, errors,
copy isolation, partial updates, stale permissions, budgets, API mapping, CLI
and dialogue behavior. Architecture tests enforce package dependencies.
