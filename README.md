# Wohnzilla

Wohnzilla is a Telegram bot that helps people find an apartment in Berlin.

You describe what you want in a normal chat: rooms, price, rental type and
area. The bot reads new listings from Telegram channels, checks them against
your filter and sends you a message when a listing fits.

> **Status:** this project is no longer maintained. The code is public as an
> example. It works, but nobody runs it as a service.

## How it works

1. A user chats with the bot. An OpenAI model turns the chat into a filter.
2. A personal Telegram account reads source chats, such as `@BerlinFlatsBot`.
3. A parser turns each new message into a listing.
4. The bot compares the listing with all active filters.
5. The bot sends a notification with a listing link and a Google Maps link.

The bot speaks English, German and Russian. It can translate its texts into
other languages with the model.

## Tech stack

- Go, PostgreSQL, Docker
- Telegram Bot API and MTProto (personal account)
- OpenAI Responses API with function tools
- Sentry (optional)

## Quick start

You need Go (version in [go.mod](go.mod)), Docker, a Telegram bot token,
Telegram API credentials and an OpenAI API key.

```sh
make setup                  # download modules and create .env
# fill in .env
docker compose up -d --wait # start PostgreSQL
make migrate-up             # create the tables
make run                    # start the bot
```

On the first start the bot asks for your Telegram phone number and login code.

## Documentation

| Guide | Contents |
| --- | --- |
| [Configuration](docs/configuration.md) | Environment variables, credentials, logs |
| [Usage](docs/usage.md) | Filters, sources, notifications |
| [Development](docs/development.md) | Build, tests, migrations, Docker |
| [Architecture](docs/architecture.md) | Packages and main design rules |

## License

[MIT](LICENSE)
