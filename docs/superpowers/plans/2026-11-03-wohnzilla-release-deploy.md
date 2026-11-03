# Wohnzilla Release Deployment Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:executing-plans after approval. Steps use checkbox syntax for tracking.

**Goal:** Register a project runner on oneapp and deploy published stable releases through the existing production Compose file.

**Architecture:** Keep checks, image builds and publishing on GitHub-hosted runners. Add a deployment job to the existing release workflow that consumes the exact published image digest and runs on a repository-scoped oneapp runner. Keep runtime credentials on the server and all scripts and documentation in this repository.

**Tech Stack:** GitHub Actions, repository self-hosted runner, Linux systemd, Docker Compose, GHCR, existing PostgreSQL.

**Spec:** The release requirements in this chat: Wohnzilla production credentials, one repository, Docker Compose, stable version release deployment, local docs directory, no database backups or local data import.

## Global Constraints

- Merge reviewed PR #4 before implementation branches from main; verify its exact head and successful CI first.
- A published stable vX.Y.Z release is the only automatic deployment trigger. Pushes, pull requests, drafts and prereleases do not deploy.
- Release source must belong to main. Reject conflicting version/image mappings and automatic deployment of an older release after a newer one.
- Deploy an immutable ghcr.io/imbpp123/wohnzilla@sha256:... image. Retain its version, source commit and digest as deployment state.
- Use a repository-scoped runner named oneapp-wohnzilla with a unique wohnzilla-production label and a dedicated operating system user and service.
- Do not schedule pull request checks or builds on the production runner. Do not treat runner labels as a security boundary.
- Keep /etc/wohnzilla/production.env root-owned with mode 0600; do not copy application secrets to GitHub. Choose the smallest explicit privilege boundary that supports private Compose settings.
- Use the job-scoped GITHUB_TOKEN for GHCR package access where repository permissions allow it; do not leave persistent registry credentials on the host.
- Allow only one deployment at a time, with workflow concurrency and a host lock. Do not interrupt an active deployment.
- Do not create database backups, copy staging data or run automatic down migrations. Image rollback requires a compatible schema.
- Do not publish the first production release in this implementation stage. The server Telegram session is not created yet.

## Review Focus

- Simultaneous or delayed release jobs must not overwrite a newer successful deployment.
- A failed pull or preflight must leave the existing application running.
- A migration or startup failure must not record a successful deployment or expose private output.
- A repeated successful release must be safe, while a conflicting digest for its version must be refused.
- A missing Telegram session must fail before stopping the application; container running alone does not prove both Telegram clients are ready.

### Task 1: Implement the deployment boundary

**Files:** Add scripts/deploy.py and scripts/test_deploy.py; update compose.production.yaml only if needed for readiness; add docs/deployment.md.

**Interfaces:** Consume a validated version, main commit and immutable image reference. Read existing protected runtime settings on oneapp. Produce a successful deployment record only after readiness checks.

- [ ] Write and run failing tests for invalid inputs, version/digest conflicts, concurrent deployment, out-of-order releases, missing session, pull failure, migration failure, startup failure and safe repeat.
- [ ] Implement preflight, host lock, image pull and version verification before application stop.
- [ ] Stop the previous instance, run up migrations from that exact image and start the service with the existing Compose file and persistent session directory.
- [ ] Check both Telegram clients are ready, expected version/commit and absence of restart loops before recording success.
- [ ] Provide an explicit previous-image rollback operation; refuse incompatible schema rollback and never run down migrations automatically.
- [ ] Run offline tests and integration checks on disposable Compose/database fixtures, including the actual deployment command. Production application remains stopped.

### Task 2: Extend the release workflow

**Files:** Modify .github/workflows/release.yml and its validation tests; update Makefile and CI test commands if needed.

**Interfaces:** The publish job outputs the exact pushed digest; the deploy job consumes it after all checks and publishing succeed.

- [ ] Test release/main provenance, stable version gating, digest propagation and production deployment serialization.
- [ ] Add publish outputs and the deployment job targeting the unique project runner label.
- [ ] Set minimum job permissions and temporary registry authentication. Keep app credentials on the server.
- [ ] Add deployment version/commit/digest and result to the GitHub run summary without private values.
- [ ] Run project checks and obtain one independent review before changing the live runner setup.

### Task 3: Register and verify the project runner

**Files:** Add a repeatable runner setup script with tests where logic is non-trivial; document the service and verification commands in docs/deployment.md.

**Interfaces:** Consume a short-lived repository runner registration token through protected input. Produce an online repository runner and a persistent system service.

- [ ] Inspect current runners, account privileges, host resources and GitHub permissions; preserve unrelated services.
- [ ] Install the supported official runner with verified download checksum under the dedicated user; register it only for imbpp123/ai-apartbot.
- [ ] Configure service auto-start and explicit deployment privileges without broad passwordless sudo.
- [ ] Verify repository identity, runner labels, service restart, Docker/Compose access and GHCR access through a harmless GitHub job. No application startup or migrations.
- [ ] Open the implementation PR and wait for real GitHub CI. Keep it available for review.

## Later: First production release

After the implementation is reviewed and merged, choose the first version, prepare the Telegram account session interactively on oneapp, stop any local production-token process and publish the stable release. Verify real release-triggered deployment, version/commit, both Telegram clients, bot dialogue and production Sentry. Telegram code/2FA input may require the user; it is not a GitHub secret. Finish with the previously requested concise documentation cleanup under docs/ and a short README with links.
