# Development

Use the Go version in [go.mod](../go.mod), Docker with Compose and golangci-lint v2
compatible with that Go version. Create a separate test bot and session before
local execution; [configuration](configuration.md) explains the required values.
The existing production token/session must stay inactive locally after migration.

## Local setup

```sh
make setup
docker compose up -d --wait
make migrate-up
make run
```

`make setup` downloads modules and creates `.env` from the example without
replacing an existing file. Fill its private values before starting. Local
PostgreSQL data is staging data; it is not imported into production.
`make telegram` is an alias for `make run`; both start the bot and personal client.
A new session prompts for Telegram login in the terminal.

## Builds

```sh
make build VERSION=v1.2.3
./bin/apartbot --help
./bin/apartbot --version
./bin/migrate --help
./bin/migrate --version
make image VERSION=v1.2.3 IMAGE=wohnzilla:v1.2.3
```

`COMMIT` defaults to the current Git commit. Both binaries share version/commit;
direct `go run` uses `dev`/`unknown`. Help and version work without credentials.
Prompts, schemas and migrations are embedded, so rebuild after changing them.
The Docker build defaults to Linux amd64; `PLATFORM` selects another architecture.
It excludes local settings, sessions and Git metadata from the build context.

## Migrations

```sh
make migrate-status
make migrate-up
make migrate-down
```

Stop the old application before migrations. Only `DATABASE_URL` is required;
binaries use `./bin/migrate up|down|status`. Down migrations may delete data.
Add numbered SQL files under [migrations](../migrations); never edit a migration
already applied to a shared database. Runtime startup does not apply migrations.
Production updates use [release deployment](deployment.md), without automatic down
migrations or database backups.
To roll back migration 19, first replace or clear any exact room conditions.
The rollback stops if dropping the column would broaden a saved filter.

## Checks

```sh
make check
go vet ./...
make build
TEST_DATABASE_URL='postgresql://<test-credentials>/<test-database>' make test-integration
```

`make check` runs race tests, release-tag and server-script tests, lint and Go
format checks. `make coverage` reports test coverage. PostgreSQL integration uses
an isolated disposable database; never supply production access. The test command
requires its service and does not silently substitute unit tests.

For server-script integration, start a fresh disposable PostgreSQL container and
run `SETUP_POSTGRES_CONTAINER=<container> make test-server`. This modifies that test
container and creates additional disposable Compose fixtures. It verifies actual
migrations, authentication rules and literal environment values; Telegram readiness
is a fixture, not live authorization.

[CI](../.github/workflows/ci.yml) also builds the production image and checks both
entry points and Compose configuration. All changes run on GitHub-hosted runners;
the One App runner is reserved for releases and explicit diagnostics. See
[project rules](../AGENTS.md) for code and test conventions.
