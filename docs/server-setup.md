# Production server preparation

All deployment files and scripts belong to this repository. Documentation is kept
in this `docs/` directory. Preparation does not start the bot, apply migrations,
copy local database data or create database backups.

## Requirements

The Linux host needs Docker with Compose raw environment support, Python 3,
PostgreSQL and `psql`. Run preparation as root. The script uses the existing local
`postgres` system account through `runuser`; it does not install another database
server or change its listeners.

## Prepare

Run the reviewed [preparation script](../scripts/prepare_server.py) on the server,
passing a JSON object of application environment values on stdin:

```sh
sudo python3 /opt/wohnzilla/prepare_server.py < /path/to/private-settings.json
```

For the first run, transfer the script before invoking it; `/opt/wohnzilla` is
created by preparation. Keep the private input outside Git with owner-only
permissions, or pass it directly over SSH stdin. Never include values in command
arguments or enable shell tracing while handling them.

Required keys are the application's OpenAI and Telegram credentials and model,
plus `SENTRY_DSN`. Optional application settings have the same names as
[the environment example](../.env.example). The acceptance channel is preserved.
The script replaces `DATABASE_URL`, `TELEGRAM_SESSION_PATH` and the Sentry
environment with production values. Local `POSTGRES_*` settings are omitted.

The script creates:

| Object | Access |
| --- | --- |
| PostgreSQL database and login `wohnzilla` | Owner of its own database; no administrative attributes or other role memberships |
| `/etc/wohnzilla/production.env` | Root-owned, mode `0600`, generated database password |
| `/srv/wohnzilla/telegram` | UID/GID `65532:65532`, mode `0700` |
| `/opt/wohnzilla` | Root-owned deployment directory |

The login is allowed only for database `wohnzilla` through `127.0.0.1`. A managed
block is placed before the existing PostgreSQL authentication rules. The original
rules stay in their original order. The script validates the file and reloads
PostgreSQL configuration without restarting the database. It retains a private
copy of the previous authentication configuration for error rollback; this is not
a database dump.

Production environment values are literal, without shell quotes or interpolation.
Dollar signs, quotes, Unicode and backslashes reach the container unchanged through
the Compose `raw` format. Do not source this file as a shell script or use it as a
Compose CLI interpolation file.

## Repeat and verify

Repeated preparation retains the password and configuration. It refuses changed
settings, unexpected file ownership or permissions, symlinks, elevated roles and
an existing role/database without its managed private configuration. It does not
silently rotate credentials or adopt unrelated objects. A partial failure keeps
the private credentials so the same preparation can be retried safely.

After preparation, verify:

- Password login works from a temporary host-network container as UID `65532`.
- That login cannot connect to the other databases or create roles/databases.
- Application tables are absent and a temporary write probe is rolled back.
- Compose accepts the private environment and required paths.
- Existing services and PostgreSQL process remain running.
- Repeating preparation leaves the private configuration unchanged.

Before publishing the first release, follow [session transfer](deployment.md#first-release-session).
The release deployment applies up migrations; interactive login is needed only if
Telegram rejects the transferred authorization. Database backup and restore
automation are excluded from the release plan.

## Tests

```sh
make test-server
SETUP_POSTGRES_CONTAINER=<fresh-postgres-container> make test-server
```

The first command runs offline unit tests. The second also checks real role and
database creation, special password characters, authentication isolation and
literal Compose environment values. Use an isolated fresh PostgreSQL container;
the integration test creates `wohnzilla` and changes its test authentication file.
`SETUP_POSTGRES_ADMIN` selects the container's bootstrap user (default `postgres`).
