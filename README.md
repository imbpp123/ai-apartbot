# Wohnzilla

A Telegram apartment-search bot for Berlin, written in Go. It collects listings
through a personal Telegram account, matches active filters and sends notifications
through `@wohnzilla_bot`. PostgreSQL stores application state; OpenAI handles filter
dialogues. The binary is named `apartbot`.

See the [documentation](docs/README.md) for setup, configuration, usage and operations.
Production runs on One App through Docker Compose and stable GitHub releases.

For contributors, see [development](docs/development.md) and [project rules](AGENTS.md).
