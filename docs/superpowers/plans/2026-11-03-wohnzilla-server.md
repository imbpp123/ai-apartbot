# Wohnzilla Server Preparation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Prepare an empty production database and private runtime configuration on oneapp without starting the bot.

**Architecture:** Keep one root-run Python standard-library preparation script in this repository. Read application settings as JSON from stdin, generate and retain a database password on the server, and use local PostgreSQL administration through psql. Manage only Wohnzilla paths, database, role and a role-specific HBA block. Production Compose reads literal environment values.

**Tech Stack:** Python 3, PostgreSQL 18, psql, SSH, Docker Compose.

**Spec:** Approved server preparation step in this chat. One repository only. Documentation is Markdown under this repository's docs directory. Preserve all local production settings including the acceptance channel; never copy local database data. Do not start the application or create the Telegram session yet.

## Global Constraints

- New database and login role are named wohnzilla. No superuser, database creation, role creation, replication, bypass-RLS privileges or inherited role memberships.
- Only TCP localhost access to the wohnzilla database is allowed for that role.
- Preserve every existing PostgreSQL authentication rule and all other services.
- Use /etc/wohnzilla/production.env (root, 0600), /srv/wohnzilla/telegram (65532:65532, 0700), and /opt/wohnzilla (root).
- Existing credentials and files must not be replaced silently. Repeating preparation must retain the database password.
- Read secrets from protected stdin, not arguments; never print them or commit them.
- Force production Sentry environment, local server DATABASE_URL and container session path. Keep other application values intact.
- No migrations, local data transfer, service startup, release publication or deployment in this step.
- Do not create database backups or backup schedules. The user removed database backup and restore work from the release plan.

## Review Focus

- Re-running with existing role/database/config must preserve credentials and data.
- Configuration values with quotes, dollar signs, backslashes and Unicode must survive Compose unchanged.
- Unknown or multiline input and symlink/conflicting files must fail before unsafe changes.
- HBA rules must affect only wohnzilla and retain the original rules in their original order.
- SQL secrets must remain out of command arguments, output and statement logs.

### Task 1: Prepare and verify server environment

**Files:**
- Create scripts/prepare_server.py and scripts/test_prepare_server.py.
- Modify Makefile and CI to run the preparation unit tests.
- Modify compose.production.yaml to use raw environment values.
- Create docs/server-setup.md; README links to it.

**Interfaces:**
- Consumes application settings as a JSON object on stdin; Python and psql on oneapp.
- Produces private runtime settings, an empty database, isolated database login and application directories.

- [ ] Step 1: Write tests for environment validation/serialization, HBA isolation and preservation, existing-state refusal, idempotency, permissions and SQL escaping; run them RED before implementation.
- [ ] Step 2: Implement the preparation boundary and run the tests GREEN. Test database creation and role permissions on an isolated PostgreSQL 18 container.
- [ ] Step 3: Validate Compose with difficult literal values. Document preparation and safe repeated use in docs/server-setup.md.
- [ ] Step 4: Run relevant checks and request independent review before changing the live server. Fix important findings with regression tests.
- [ ] Step 5: Transfer the reviewed script and private settings over SSH stdin. Run it as root on oneapp.
- [ ] Step 6: Verify real login from a container under UID 65532, rejection for other databases, private file modes, an empty database and unchanged existing services. Repeat preparation to prove password retention.
- [ ] Step 7: Open a PR, verify GitHub CI and report the result for review. Keep the bot stopped.

**Expected:** Server prerequisites are usable and repeatable, no production secrets are in Git, no existing service is changed, and the application database has no application tables or imported data.
