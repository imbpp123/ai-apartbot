# Development

You need:

- Go, the version from [go.mod](../go.mod);
- Docker with Compose;
- [golangci-lint](https://golangci-lint.run), the version from [ci.yml](../.github/workflows/ci.yml).

Use a separate test bot and Telegram session for local work.

golangci-lint must be built with the Go version of this project. If it reports
that its Go version is too old, build it yourself with the two versions:

```sh
GOTOOLCHAIN=go<version> go install github.com/golangci/golangci-lint/v2/cmd/golangci-lint@<version>
```

The [README](../README.md#quick-start) shows how to start the bot. `make setup`
does not overwrite an existing `.env`. `make help` lists all commands.

## Checks

```sh
make check      # race tests, lint and format check
make coverage   # test coverage
```

The PostgreSQL integration tests need a test database. Each test creates its own
schema there and deletes it at the end:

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

## Postal code table

Listings without an Ortsteil in the address get their localities from the
postal code. The table is generated from the "Adressen Berlin" open data set
of Geoportal Berlin (license: Datenlizenz Deutschland - Zero - 2.0):

```sh
make postalcodes
```

It downloads the data set (about 400,000 addresses) into `.cache/postalcodes/`
and writes `internal/domain/postal_localities_gen.go`. The generator fails when
the data has an Ortsteil name that the bot does not know. Run `make check` and
commit the table. The download is not committed.

## Build

```sh
make build VERSION=v1.0.0
./bin/apartbot --version
./bin/migrate --help
```

Prompts, tool schemas and migrations are embedded in the binaries.
Rebuild after you change them.

## Docker image

```sh
make image VERSION=v1.0.0 IMAGE=wohnzilla:v1.0.0
```

A stable GitHub release `vX.Y.Z` runs the checks and publishes
`ghcr.io/imbpp123/wohnzilla:vX.Y.Z` ([release workflow](../.github/workflows/release.yml)).
Deployment is manual, see [operations](operations.md).

## Acceptance channel

You can test the parser and the filter by hand:

1. Create a private channel and add the personal account to it.
2. Start the bot from the personal account.
3. Put the channel invite link into `TELEGRAM_ACCEPTANCE_CHAT`.
4. Post or forward a fresh listing into the channel.

The bot checks the post against the personal account's active filter and sends
the account a report in Russian. The result is `matched`, `not_matched`,
`insufficient_data`, `parse_error` or `ignored`. Other users do not get these posts.
