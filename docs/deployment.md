# Release deployment

All scripts and configuration are in this repository. See [server setup](server-setup.md)
for the empty database and private paths, and [configuration](configuration.md) for
environment values. The application uses Linux host networking with native PostgreSQL,
a read-only filesystem and its persistent session bind mount. Logs rotate at 10 MB
with three files. No application port is published.

## Runner setup

Oneapp uses the repository runner `oneapp-wohnzilla`, label `wohnzilla-production`,
under user `wohnzilla-runner`. Its service is `wohnzilla-runner.service`; its files
are under `/opt/wohnzilla-runner`. Checks and image builds stay on GitHub-hosted
runners. The server runner is used only for deployment and explicit diagnostics.

An administrator runs [setup_runner.py](../scripts/setup_runner.py) as root with
a reviewed source directory containing `deploy.py` and `compose.production.yaml`:

```sh
sudo python3 /path/to/reviewed/setup_runner.py /path/to/reviewed < /path/to/private-runner-input.json
```

The JSON input has `version`, `url`, `sha256` from an official Linux x64 runner
release and a short-lived repository registration `token`. Keep input private or
pass it directly through SSH stdin. The script verifies the archive checksum and
entries before extraction, checks existing runner identity, installs the root
deployment helper and a limited sudo rule, and starts the service. It does not
start the application. Repeating setup retains the registered runner; automatic
runner updates remain enabled. It does not install system packages.

The runner has no Docker group membership or general sudo access. Its only sudo
command is isolated Python running `/opt/wohnzilla/deploy.py`. That helper has fixed
production paths and accepts only `check`, validated release deployment metadata,
or rollback to a recorded previous image. Updating the helper and Compose file
requires an administrator to install the reviewed versions again.

```sh
sudo systemctl status wohnzilla-runner
sudo systemctl restart wohnzilla-runner
sudo journalctl -u wohnzilla-runner -n 50
```

## Release flow

Publish a stable GitHub Release tagged `vX.Y.Z` at a commit on `main`. Drafts,
prereleases, pushes and pull requests do not deploy. The workflow validates the
source, runs CI, publishes the versioned image, then passes its exact digest to
the server runner. A manually dispatched release workflow runs diagnostics only.

The deployment helper receives registry credentials as a JSON object on stdin
with `registry_user` and `registry_token`. The workflow supplies its short-lived
`GITHUB_TOKEN`; application credentials remain in `/etc/wohnzilla/production.env`.
Registry authentication is stored in a private temporary directory and removed
when the helper exits. Private subprocess output is never printed.

```sh
sudo /usr/bin/python3 -I /opt/wohnzilla/deploy.py check < /path/to/private-registry-input.json
sudo /usr/bin/python3 -I /opt/wohnzilla/deploy.py deploy v1.2.3 '<full-commit>' 'ghcr.io/imbpp123/wohnzilla@sha256:<digest>' < /path/to/private-registry-input.json
```

Deployment checks the protected files, personal-account session, database and
Compose configuration before stopping anything. It pulls and verifies both
binary versions, stops the previous instance, runs the target image's up
migrations, and starts the application. Success needs both Telegram clients and
the expected build in the new container logs, with no restarts over a ten-second
readiness window. A container that is merely running is insufficient.

`/srv/wohnzilla/deployment.json` stores the last successful and previous deployment,
the highest successful version, applied migration versions, and pinned version to
commit/digest mappings. `/run/wohnzilla/deploy.lock` prevents concurrent operations.
The workflow also serializes production deployments without interrupting an
active update. A repeated current release checks readiness without restarting;
conflicting image metadata and automatic downgrades are refused.

Pull and preflight failures leave the existing application running. A migration
failure leaves it stopped; some up migrations may already have committed. Startup
failures stop the new container and retain the last successful deployment record.
Review the failure before retrying; records describe the last successful release,
not a guarantee that it is still running.

## First release session

The production database starts empty. An existing Telegram authorization file is
separate from database data and can be transferred before publishing:

1. Fully stop the old local application and any tool using that session.
2. Transfer only its configured session file through SSH to
   `/srv/wohnzilla/telegram/account.json`, with UID/GID `65532:65532` and mode `0600`.
   Keep the existing directory owner-only. Refuse an unexpected destination file.
3. Compare checksums without printing the contents; retain the same Telegram API
   credentials. Never commit the session or place it in an image or Actions artifact.
4. Keep the local copy inactive. Development and test messages need an independently
   authorized session or Telegram app; the transferred key cannot be used in parallel.

Publish the stable release only after transfer. The deployment helper creates the
schema with up migrations, then the application verifies Telegram authorization.
No staging records are imported and no pre-release application run is needed.

If Telegram has revoked the session, deployment stops the failed container.
An administrator can authorize interactively using that already-pulled release:

```sh
sudo env WOHNZILLA_IMAGE='ghcr.io/imbpp123/wohnzilla@sha256:<digest>' \
  WOHNZILLA_ENV_FILE=/etc/wohnzilla/production.env \
  WOHNZILLA_SESSION_DIR=/srv/wohnzilla/telegram \
  docker compose -p wohnzilla -f /opt/wohnzilla/compose.production.yaml \
  run --rm --no-deps application
```

Stop this interactive process before retrying only the failed deployment job at
the same version/commit/digest. Do not move the existing tag to different code.
Code fixes require a new patch release. Check both client readiness messages,
source/acceptance access, deployed metadata and actual bot dialogue; a session
file's existence alone does not prove authorization.

## Rollback

Rollback is explicit and runs no migrations:

```sh
sudo /usr/bin/python3 -I /opt/wohnzilla/deploy.py rollback < /path/to/private-registry-input.json
```

It uses only the recorded previous image and refuses to proceed unless its
recorded migration versions exactly match the current database. It retains the
highest successful version so a delayed automatic deployment cannot undo a newer
release. There are no database backups or automatic down migrations.

There is no previous application image to roll back to on the first release.
Inspect the failure and retry deliberately; do not reset production data.

## Operations

After deployment, open a root shell on oneapp (`sudo -i`) and load the exact
recorded image and private paths before using Compose:

```sh
export WOHNZILLA_IMAGE="$(python3 -c 'import json; print(json.load(open("/srv/wohnzilla/deployment.json"))["current"]["image"])')"
export WOHNZILLA_ENV_FILE=/etc/wohnzilla/production.env
export WOHNZILLA_SESSION_DIR=/srv/wohnzilla/telegram
docker compose -p wohnzilla -f /opt/wohnzilla/compose.production.yaml ps
docker compose -p wohnzilla -f /opt/wohnzilla/compose.production.yaml logs --tail 100 application
docker compose -p wohnzilla -f /opt/wohnzilla/compose.production.yaml restart application
```

Run these as the server administrator with root access to the private configuration.
Do not run `up` from a different project name or start a second token/session owner.
Manual restart reuses authorization and data; application updates go through releases.

## Verification

After a release, query Sentry Logs in `botskynet/wohnzilla` with environment
`production` and release `wohnzilla@<version>`. Confirm actual startup records,
including `starting apartbot`, `Telegram bot ready; starting long polling` and
`Telegram account ready`, with the deployed commit. These INFO records should
arrive while the application keeps running. The Issues view contains error
events and does not replace the Logs view. Existing local logs are not replayed.

`make test-server` runs offline validation and failure-path tests. With
`SETUP_POSTGRES_CONTAINER` pointing to a fresh disposable PostgreSQL container,
it also tests server preparation and a separate Compose deployment fixture.
That fixture uses real Go migrations and PostgreSQL, substitutes local image
routing for GHCR, and uses fixture Telegram readiness logs. Actual GHCR access and
installed-helper execution are checked by the runner diagnostics workflow.

For a real Sentry check, keep the root-shell variables from Operations and run a
separate container of that exact image with a deliberately missing database URL:

```sh
docker compose -p wohnzilla -f /opt/wohnzilla/compose.production.yaml run --rm --no-deps -e DATABASE_URL= application
```

Expected: exit code `1` and `configuration failed`. This uses the application's real
Sentry initialization with its production environment and stops before Telegram or
OpenAI clients start; it does not crash the running service. Confirm the new event
in `botskynet/wohnzilla`, including environment `production`, release
`wohnzilla@<version>`, source commit and readable file/function/line frames. An empty
error search alone is not proof of delivery. Label the event as a deliberate check
in the acceptance report; do not confuse it with a service startup failure.
