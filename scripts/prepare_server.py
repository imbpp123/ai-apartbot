#!/usr/bin/env python3
"""Prepare Wohnzilla prerequisites. Read private application settings from stdin."""

import json
import os
from pathlib import Path
import re
import secrets
import stat
import subprocess
import sys
import tempfile
from urllib.parse import quote, unquote


HBA_BEGIN = "# BEGIN Wohnzilla"
HBA_BLOCK = """# BEGIN Wohnzilla
host wohnzilla wohnzilla 127.0.0.1/32 scram-sha-256
host all wohnzilla 0.0.0.0/0 reject
host all wohnzilla ::/0 reject
local all wohnzilla reject
# END Wohnzilla

"""
ENV_HEADER = "# Wohnzilla production settings. Literal values; do not source this file.\n"
REQUIRED = {
    "OPENAI_API_KEY", "OPENAI_MODEL", "TELEGRAM_BOT_TOKEN", "TELEGRAM_API_ID",
    "TELEGRAM_API_HASH", "SENTRY_DSN",
}
OPTIONAL = {
    "OPENAI_REQUEST_TIMEOUT", "OPENAI_MAX_RETRIES", "OPENAI_MAX_OUTPUT_TOKENS",
    "APARTBOT_MAX_TOOL_CALLS", "APARTBOT_MAX_MODEL_ROUNDS",
    "APARTBOT_MAX_CONCURRENT_TURNS", "APARTBOT_USER_QUEUE_SIZE",
    "TELEGRAM_SOURCE_CHATS", "TELEGRAM_ACCEPTANCE_CHAT", "TELEGRAM_SESSION_PATH",
    "SENTRY_ENVIRONMENT",
}
LOCAL_DATABASE = {"DATABASE_URL", "POSTGRES_DB", "POSTGRES_USER", "POSTGRES_PASSWORD", "POSTGRES_PORT"}


class SetupError(Exception):
    pass


def production_values(source, password):
    if not isinstance(source, dict) or set(source) - REQUIRED - OPTIONAL - LOCAL_DATABASE:
        raise SetupError("Unknown application setting")
    for name, value in source.items():
        if not isinstance(value, str) or any(char in value for char in "\r\n\0"):
            raise SetupError("Application settings must be single-line strings")
    for name in sorted(REQUIRED):
        if not source.get(name, "").strip():
            raise SetupError("Missing required setting: " + name)
    if not re.fullmatch(r"[0-9]+", source["TELEGRAM_API_ID"]) or not 0 < int(source["TELEGRAM_API_ID"]) <= 2147483647:
        raise SetupError("TELEGRAM_API_ID must be a positive 32-bit integer")
    result = {key: value for key, value in source.items() if key not in LOCAL_DATABASE}
    result.update(
        DATABASE_URL="postgresql://wohnzilla:" + quote(password, safe="") + "@127.0.0.1:5432/wohnzilla?sslmode=disable",
        SENTRY_ENVIRONMENT="production",
        TELEGRAM_SESSION_PATH="/var/lib/wohnzilla/telegram/account.json",
    )
    return result


def environment_text(values):
    return ENV_HEADER + "".join(key + "=" + values[key] + "\n" for key in sorted(values))


def parse_environment(text):
    values = {}
    for line in text.split("\n"):
        if not line or line.startswith("#"):
            continue
        key, separator, value = line.partition("=")
        if not separator or not re.fullmatch(r"[A-Z][A-Z0-9_]*", key) or key in values:
            raise SetupError("Invalid private environment file")
        values[key] = value
    return values


def read_private_environment(path):
    try:
        info = path.lstat()
    except FileNotFoundError:
        return None
    if not stat.S_ISREG(info.st_mode) or info.st_uid != os.geteuid() or stat.S_IMODE(info.st_mode) != 0o600:
        raise SetupError("Private environment must be a regular owner-only file")
    text = path.read_text()
    if not text.startswith(ENV_HEADER):
        raise SetupError("Existing environment is not managed by this script")
    return parse_environment(text)


def write_private(path, text):
    descriptor = os.open(path, os.O_WRONLY | os.O_CREAT | os.O_EXCL, 0o600)
    with os.fdopen(descriptor, "w") as output:
        output.write(text)
        output.flush()
        os.fsync(output.fileno())


def ensure_directory(path, mode, owner):
    if path.is_symlink():
        raise SetupError("Application directory must not be a symlink")
    if path.exists():
        info = path.stat()
        if not path.is_dir() or stat.S_IMODE(info.st_mode) != mode or (info.st_uid, info.st_gid) != owner:
            raise SetupError("Existing application directory has unexpected ownership or permissions")
        return
    path.mkdir(mode=mode)
    os.chmod(path, mode)
    os.chown(path, *owner)


def hba_text(original):
    if HBA_BEGIN in original or "# END Wohnzilla" in original:
        if not original.startswith(HBA_BLOCK) or original.count(HBA_BEGIN) != 1 or original.count("# END Wohnzilla") != 1:
            raise SetupError("Existing Wohnzilla access rules differ; review them before preparation")
        return original
    return HBA_BLOCK + original


def replace_hba(path, text):
    info = path.lstat()
    if not stat.S_ISREG(info.st_mode):
        raise SetupError("PostgreSQL authentication file must be a regular file")
    descriptor, temporary = tempfile.mkstemp(prefix=".wohnzilla-", dir=path.parent)
    with os.fdopen(descriptor, "w") as output:
        os.fchmod(output.fileno(), stat.S_IMODE(info.st_mode))
        os.fchown(output.fileno(), info.st_uid, info.st_gid)
        output.write(text)
        output.flush()
        os.fsync(output.fileno())
    os.replace(temporary, path)


def sql_string(value):
    return "'" + value.replace("'", "''") + "'"


def validate_database_state(state, managed):
    role, owner = state["role"], state["database_owner"]
    if not managed and (role is not None or owner is not None):
        raise SetupError("Wohnzilla database or role already exists without managed credentials")
    if owner is not None and owner != "wohnzilla":
        raise SetupError("Wohnzilla database has a different owner")
    if role is not None:
        if not role["login"] or any(role[key] for key in ["super", "createdb", "createrole", "replication", "bypassrls", "memberships"]):
            raise SetupError("Existing Wohnzilla role has unexpected privileges")
    if state.get("other_databases", 0):
        raise SetupError("Wohnzilla role owns another database")


class Postgres:
    def __init__(self, command=None):
        self.command = command or ["runuser", "-u", "postgres", "--", "psql"]

    def query(self, sql):
        prefix = "SET log_statement = 'none'; SET log_min_duration_statement = -1; SET log_min_duration_sample = -1; SET log_duration = off; SET log_min_error_statement = 'panic'; SET standard_conforming_strings = on;\n"
        result = subprocess.run(
            self.command + ["-X", "-q", "-A", "-t", "-w", "-v", "ON_ERROR_STOP=1", "-d", "postgres"],
            input=prefix + sql, capture_output=True, text=True, timeout=30,
        )
        if result.returncode:
            raise SetupError("PostgreSQL command failed; no credentials were printed")
        return result.stdout.strip()

    def inspect(self):
        return json.loads(self.query("""
SELECT json_build_object(
 'role', (SELECT json_build_object('super', rolsuper, 'createdb', rolcreatedb,
   'createrole', rolcreaterole, 'replication', rolreplication, 'bypassrls', rolbypassrls,
   'login', rolcanlogin, 'memberships', (SELECT count(*) FROM pg_auth_members WHERE member = r.oid))
   FROM pg_roles r WHERE rolname = 'wohnzilla'),
 'database_owner', (SELECT pg_get_userbyid(datdba) FROM pg_database WHERE datname = 'wohnzilla'),
 'other_databases', (SELECT count(*) FROM pg_database WHERE datname <> 'wohnzilla' AND datdba = (SELECT oid FROM pg_roles WHERE rolname = 'wohnzilla'))
);
"""))

    def provision(self, password, state):
        if state["role"] is None:
            self.query("SET password_encryption = 'scram-sha-256'; CREATE ROLE wohnzilla LOGIN NOINHERIT NOSUPERUSER NOCREATEDB NOCREATEROLE NOREPLICATION NOBYPASSRLS PASSWORD " + sql_string(password) + ";")
        if state["database_owner"] is None:
            self.query("CREATE DATABASE wohnzilla OWNER wohnzilla TEMPLATE template0 ENCODING 'UTF8';")
        self.query("REVOKE ALL ON DATABASE wohnzilla FROM PUBLIC;")

    def verify_connection(self, password):
        environment = dict(os.environ, PGPASSWORD=password)
        result = subprocess.run(
            self.command + ["-X", "-q", "-A", "-t", "-w", "-h", "127.0.0.1", "-U", "wohnzilla", "-d", "wohnzilla", "-c", "SELECT current_user;"],
            env=environment, capture_output=True, text=True, timeout=15,
        )
        if result.returncode or result.stdout.strip() != "wohnzilla":
            raise SetupError("Wohnzilla database login failed; credentials were not changed")

    def check_hba(self, directory):
        path = Path(self.query("SHOW hba_file;"))
        if not stat.S_ISREG(path.lstat().st_mode):
            raise SetupError("PostgreSQL authentication file must be a regular file")
        original = path.read_text()
        proposed = hba_text(original)
        snapshot = directory / "pg_hba.before-wohnzilla.conf"
        if proposed != original and (snapshot.exists() or snapshot.is_symlink()):
            raise SetupError("An earlier authentication snapshot exists; review the current file")
        if self.query("SELECT count(*) FROM pg_hba_file_rules WHERE error IS NOT NULL;") != "0":
            raise SetupError("PostgreSQL access rules contain errors")
        return path, original, proposed

    def install_hba(self, directory):
        path, original, proposed = self.check_hba(directory)
        if proposed == original:
            return
        if path.is_symlink() or path.read_text() != original:
            raise SetupError("PostgreSQL access file changed during preparation")
        write_private(directory / "pg_hba.before-wohnzilla.conf", original)
        replace_hba(path, proposed)
        try:
            if self.query("SELECT count(*) FROM pg_hba_file_rules WHERE error IS NOT NULL;") != "0":
                raise SetupError("PostgreSQL rejected the new access rules")
            if self.query("SELECT pg_reload_conf();") != "t":
                raise SetupError("PostgreSQL did not reload access rules")
        except SetupError:
            if path.read_text() == proposed:
                replace_hba(path, original)
                self.query("SELECT pg_reload_conf();")
            raise


def prepare(source, root=Path("/"), database=None, session_owner=(65532, 65532)):
    production_values(source, "preflight")
    directory = root / "etc/wohnzilla"
    config = directory / "production.env"
    existing = read_private_environment(config)
    database = database or Postgres()
    state = database.inspect()
    validate_database_state(state, managed=existing is not None)
    database.check_hba(directory)
    password = secrets.token_urlsafe(48)
    if existing is not None:
        match = re.fullmatch(r"postgresql://wohnzilla:([^@]+)@127\.0\.0\.1:5432/wohnzilla\?sslmode=disable", existing.get("DATABASE_URL", ""))
        if not match:
            raise SetupError("Existing database credentials have an unexpected target")
        password = unquote(match.group(1))
    values = production_values(source, password)
    if existing is not None and existing != values:
        raise SetupError("Existing production settings differ; update them explicitly")
    owner = (os.geteuid(), os.getegid())
    for path, mode, path_owner in [
        (directory, 0o700, owner),
        (root / "srv/wohnzilla", 0o755, owner),
        (root / "srv/wohnzilla/telegram", 0o700, session_owner),
        (root / "opt/wohnzilla", 0o755, owner),
    ]:
        ensure_directory(path, mode, path_owner)
    if existing is None:
        write_private(config, environment_text(values))
    database.provision(password, state)
    database.install_hba(directory)
    database.verify_connection(password)


def main():
    try:
        if os.geteuid() != 0:
            raise SetupError("Run preparation as root")
        prepare(json.load(sys.stdin))
    except SetupError as error:
        print(str(error), file=sys.stderr)
        return 1
    except (OSError, ValueError, subprocess.SubprocessError):
        print("Server preparation failed; check the private input and local PostgreSQL", file=sys.stderr)
        return 1
    print("Wohnzilla database, access rules and private configuration prepared. Bot not started.")
    return 0


if __name__ == "__main__":
    sys.exit(main())
