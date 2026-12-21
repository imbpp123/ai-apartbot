# Development

You need:

- Go, the version from [go.mod](../go.mod);
- Docker with Compose;
- [golangci-lint](https://golangci-lint.run) v2.

Use a separate test bot and Telegram session for local work.

## Run locally

```sh
make setup
docker compose up -d --wait
make migrate-up
make run
```

`make setup` downloads modules and creates `.env` from `.env.example`.
It does not overwrite an existing `.env`. See [configuration](configuration.md)
for the values.

## Checks

```sh
make check      # race tests, lint and format check
make coverage   # test coverage
```

The PostgreSQL integration tests need an empty test database:

```sh
TEST_DATABASE_URL='postgresql://user:password@127.0.0.1:5432/apartbot_test?sslmode=disable' make test-integration
```

Never use a production database for tests. [CI](../.github/workflows/ci.yml) runs
all checks on every pull request.

## Migrations

```sh
make migrate-status
make migrate-up
make migrate-down   # can delete data
```

The bot does not apply migrations on start. Stop the bot before you run them.
To change the schema, add a new numbered SQL file to [migrations](../migrations).
Do not edit a migration that is already applied.

## Build

```sh
make build VERSION=v1.0.0
./bin/apartbot --version
./bin/migrate --help
```

Prompts, tool schemas and migrations are embedded in the binaries.
Rebuild after you change them.

## Docker

```sh
make image VERSION=v1.0.0 IMAGE=wohnzilla:v1.0.0
```

A stable GitHub release `vX.Y.Z` runs the checks and publishes
`ghcr.io/imbpp123/wohnzilla:vX.Y.Z` ([release workflow](../.github/workflows/release.yml)).
Deployment is manual.

The image runs as user `65532` and stores the Telegram session in
`/var/lib/wohnzilla/telegram`. Mount a private directory there, so the session
survives a restart. Create the directory first and give it to user `65532`.
Otherwise Docker creates it as root, and the bot cannot save the session:

```sh
mkdir -m 700 session
sudo chown 65532:65532 session
docker run --rm wohnzilla:v1.0.0 --version
docker run --rm --network host --entrypoint /usr/local/bin/migrate --env-file prod.env wohnzilla:v1.0.0 up
docker run -it --network host --env-file prod.env -v "$PWD/session:/var/lib/wohnzilla/telegram" wohnzilla:v1.0.0
```

Docker reads `--env-file` literally, so write values without quotes.
`--network host` lets the container reach PostgreSQL on `127.0.0.1`.
`-it` is needed only for the first Telegram login.
