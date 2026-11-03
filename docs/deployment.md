# Release deployment

All scripts and configuration are in this repository. See [server setup](server-setup.md)
for the empty database and private application settings.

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
sudo /usr/bin/python3 -I /opt/wohnzilla/deploy.py deploy v1.2.3 <full-commit> ghcr.io/imbpp123/wohnzilla@sha256:<digest> < /path/to/private-registry-input.json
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

## Rollback and first start

Rollback is explicit and runs no migrations:

```sh
sudo /usr/bin/python3 -I /opt/wohnzilla/deploy.py rollback < /path/to/private-registry-input.json
```

It uses only the recorded previous image and refuses to proceed unless its
recorded migration versions exactly match the current database. It retains the
highest successful version so a delayed automatic deployment cannot undo a newer
release. There are no database backups or automatic down migrations.

Before the first release deployment, create the personal Telegram session on
oneapp interactively using the reviewed release image, then stop that interactive
process and any local production-token instance. Do not copy staging database
data. First deployment, real Telegram dialogue and production Sentry verification
are separate acceptance checks; fixture tests do not prove live Telegram access.

## Verification

`make test-server` runs offline validation and failure-path tests. With
`SETUP_POSTGRES_CONTAINER` pointing to a fresh disposable PostgreSQL container,
it also tests server preparation and a separate Compose deployment fixture.
That fixture uses real Go migrations and PostgreSQL, substitutes local image
routing for GHCR, and uses fixture Telegram readiness logs. Actual GHCR access and
installed-helper execution are checked by the runner diagnostics workflow.
