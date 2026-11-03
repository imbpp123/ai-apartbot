# Wohnzilla First Production Release Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:executing-plans after user approval. Steps use checkbox syntax for tracking.

**Goal:** Run Wohnzilla permanently on oneapp through the first stable GitHub release and finish the operator documentation.

**Architecture:** Merge PR #5, stop the local production application and transfer its existing private Telegram session to oneapp over SSH. GitHub Actions builds and publishes v1.0.0, applies migrations to the empty production database and deploys the immutable image digest using that session. No temporary bootstrap image or routine fresh authorization is needed.

**Tech Stack:** Existing Go application, Docker Compose, native PostgreSQL, SSH, GitHub Actions/GHCR, Sentry.

**Spec:** User-approved project requirements and first release plan in this chat. The user subsequently declined all filter creation and will configure his own search; infrastructure verification remains in scope.

## Global Constraints

- Proposed first stable version: v1.0.0. At planning time there are no GitHub releases and that remote tag is absent; recheck before execution.
- Use only the reviewed main commit after PR #5 merges. Record it before building or creating the release.
- Preserve production credentials, the configured model, bot @wohnzilla_bot, source account and acceptance channel. Use Sentry environment production.
- Production starts with no imported staging database data. Transfer only the existing authorized Telegram session file; up migrations create the empty production schema.
- No database backups, automatic down migrations, server reboot, separate infrastructure repository or documentation site.
- Keep only one running application process for the production bot token and one active client for the transferred Telegram authorization key. Fully stop the local application before copying; do not reuse that local session after the server starts. Future local testing needs a separately authorized session.
- Permanent deployment must use the artifact digest produced by the release workflow. No manual application startup or pre-release migrations are needed when the transferred session remains valid.
- Registration/registry credentials, application settings, login code and 2FA password must stay out of Git, command arguments and public logs.
- Changes discovered during verification need focused fixes and tests; do not hide failures by moving an existing release tag or replacing its recorded digest.

## Review Focus

- The release job requires a session file before deployment; transfer and checksum/permission verification must finish before publication.
- The local application and any tools using its old authorization key must be stopped before copying and stay stopped after server startup.
- An existing session file does not prove authorization; confirm both Telegram clients, configured source and acceptance-channel access.
- A green image build does not prove deployment; verify exact running version, commit, digest and deployment record.
- No Sentry errors does not prove telemetry; verify one controlled event from the exact production artifact without crashing the service.

### Task 1: Merge and freeze the first release source

**Interfaces:** PR #5 at a70983a7b1a4831a92d845ddfe47c6d923f40cc4 has green CI. Produces the approved main commit and proposed v1.0.0 release metadata.

- [ ] Recheck PR head, all checks and mergeability, then merge PR #5 using the expected head SHA.
- [ ] Wait for main CI and verify the runner is online with the installed helper and Compose matching the reviewed files.
- [ ] Recheck version/tag availability and record the exact main commit for v1.0.0.
- [ ] Check the private production configuration, empty application database, server resources and existing services without printing secrets.

**Expected:** Known main commit, green checks, available version, ready runner and preserved unrelated services.

### Task 2: Transfer the existing Telegram session

**Interfaces:** Consumes the existing local session and unchanged production Telegram API credentials. Produces the same private session bytes at /srv/wohnzilla/telegram/account.json; the database remains empty until release deployment.

- [ ] Stop any local production-token application and verify that no other server instance is running.
- [ ] Locate the configured local session file, verify it is regular, nonempty and private, and compare the application Telegram API credentials without printing their values.
- [ ] Transfer only that file through SSH stdin and install it atomically as /srv/wohnzilla/telegram/account.json with UID/GID65532 and mode0600. Retain directory mode0700. Refuse an unexpected existing destination instead of overwriting it.
- [ ] Compare source/destination checksums without displaying the session contents. Keep it outside Git, image layers, Actions artifacts, logs and GitHub secrets.
- [ ] Confirm the local application stays stopped and the production database still has no application tables or imported records.

**Expected:** Existing authorization transferred intact and private, no competing process, database still empty. Actual authorization is confirmed by the release startup; fresh login is a fallback only if Telegram rejects or has revoked the session.

### Task 3: Publish and deploy v1.0.0

**Interfaces:** Consumes Task 1 release metadata and Task 2 session. Produces a GitHub stable release, initialized schema and successful production deployment record.

- [ ] Create the stable v1.0.0 tag and publish its GitHub Release at the frozen main commit, with short release notes.
- [ ] Follow validation, CI, image publication and the actual server deployment job. Verify its digest output and that the job ran on oneapp-wohnzilla.
- [ ] Confirm the helper creates the production schema through up migrations and starts the permanent service with the published digest and transferred session.
- [ ] Check both Telegram clients, exact build metadata, no restart loop, production settings, and the version/commit/digest in deployment.json.
- [ ] Verify the PostgreSQL process and unrelated services remain unchanged. A failed first deployment is investigated and retried without automatic down migrations; there is no previous application release to roll back to yet.
- [ ] If the transferred session is rejected, stop the failed service, authorize interactively using the already-pulled release image, stop the interactive process and rerun only deployment with the same version/commit/digest. User login code/2FA is needed only for this fallback.

**Expected:** Complete successful release workflow and a running server application tied to its immutable published artifact.

### Task 4: Verify real operation and persistence

**Interfaces:** Consumes the running release. Produces Telegram, Sentry and restart acceptance evidence.

- [ ] Do not create filters, subscriptions or acceptance test posts. The owner explicitly chose to configure search and verify the dialogue himself. Confirm both Telegram client connections and source/acceptance access without sending test messages.
- [ ] Emit one controlled configuration error from a separate short-lived container of the exact release image. Fail before Telegram clients start; verify the event in botskynet/wohnzilla with environment production, version and commit. Do not crash the running bot or expose private values.
- [ ] Restart only the Wohnzilla application container. Confirm automatic session reuse without login prompts, both clients ready, unchanged version/digest and retained application state.
- [ ] Observe the service for ten minutes and at least several source polling cycles; check for new errors or restarts. Do not reboot or power-cycle the host.

**Expected:** Production clients and source access work, Sentry receives the controlled event, and restart retains authorization. Filters and test subscriptions are not created; real dialogue/matching acceptance is left to the owner. Long-term availability and abrupt host failure are not proven by this observation.

### Task 5: Finish concise repository documentation

**Files:** README.md, AGENTS.md, docs/deployment.md, docs/server-setup.md, docs/architecture.md; create docs/README.md and concise usage/configuration/development pages only where needed.

- [ ] Reduce root README to a short description and links to the repository's docs directory.
- [ ] Keep one maintained location for configuration, local development, bot usage, server setup, releases, restart/rollback and monitoring. Remove duplicate passages and outdated statements.
- [ ] Document session transfer, conditional fresh authorization, actual deployment/recovery limits and no-database-backup decision; update AGENTS.md documentation rules to match the user's docs requirement.
- [ ] Check local links and documented commands, run applicable project checks, and open a separate documentation PR for review. Documentation-only pushes must not deploy.

**Expected:** Operator instructions are concise, accurate and inside docs/; README is navigation. The existing local production settings remain private; provisioning a separate development bot is later work.

## Completion evidence

Record release URL and main commit, successful Actions run, deployed digest and service status, real Telegram/acceptance results, Sentry event link, controlled restart result, ten-minute observation, documentation PR and remaining limits. User input is needed for personal filter preferences and only conditionally for fresh authorization if Telegram rejects the transferred session; continue independent checks while waiting but do not invent those inputs.
