import os
from pathlib import Path
import stat
import subprocess
import tempfile
import unittest

import prepare_server as setup


def settings():
    return {
        "OPENAI_API_KEY": "test-key",
        "OPENAI_MODEL": "test-model",
        "TELEGRAM_BOT_TOKEN": "test-token",
        "TELEGRAM_API_ID": "123",
        "TELEGRAM_API_HASH": "test-hash",
        "TELEGRAM_ACCEPTANCE_CHAT": "https://t.me/+test-invite",
        "SENTRY_DSN": "https://public@example.com/1",
        "DATABASE_URL": "postgresql://local/staging",
        "POSTGRES_PASSWORD": "local-only",
    }


class FakeDatabase:
    def __init__(self):
        self.passwords = []
        self.state = {"role": None, "database_owner": None}
        self.hba_installed = False

    def inspect(self):
        return self.state

    def provision(self, password, state):
        self.passwords.append(password)

    def check_hba(self, directory):
        pass

    def install_hba(self, directory):
        self.hba_installed = True

    def verify_connection(self, password):
        if password != self.passwords[-1]:
            raise setup.SetupError("Login failed")


class PreparationTests(unittest.TestCase):
    def test_production_values_keep_app_settings_and_replace_local_database(self):
        source = settings()
        source["OPENAI_API_KEY"] = " $VALUE # 'quote' \\path ü "
        values = setup.production_values(source, "server-password")
        self.assertEqual(values["OPENAI_API_KEY"], source["OPENAI_API_KEY"])
        self.assertEqual(values["TELEGRAM_ACCEPTANCE_CHAT"], source["TELEGRAM_ACCEPTANCE_CHAT"])
        self.assertEqual(values["DATABASE_URL"], "postgresql://wohnzilla:server-password@127.0.0.1:5432/wohnzilla?sslmode=disable")
        self.assertEqual(values["SENTRY_ENVIRONMENT"], "production")
        self.assertEqual(values["TELEGRAM_SESSION_PATH"], "/var/lib/wohnzilla/telegram/account.json")
        self.assertNotIn("POSTGRES_PASSWORD", values)
        self.assertEqual(setup.parse_environment(setup.environment_text(values)), values)

    def test_invalid_input_never_includes_private_values_in_error(self):
        for change in [{"OPENAI_API_KEY": ""}, {"SENTRY_DSN": ""}, {"OPENAI_MODEL": "private\nsecret"}, {"TELEGRAM_API_ID": "bad"}, {"TELEGRAM_API_ID": "²"}, {"UNSAFE_NAME": "private-secret"}]:
            with self.subTest(change=list(change)):
                source = settings()
                source.update(change)
                with self.assertRaises(setup.SetupError) as result:
                    setup.production_values(source, "password")
                self.assertNotIn("private", str(result.exception))

    def test_hba_rules_are_first_and_preserve_existing_rules(self):
        original = "local all postgres peer\nhost market_data service 172.18.0.0/16 scram-sha-256\n"
        result = setup.hba_text(original)
        self.assertTrue(result.endswith(original))
        self.assertIn("host wohnzilla wohnzilla 127.0.0.1/32 scram-sha-256", result)
        self.assertIn("host all wohnzilla 0.0.0.0/0 reject", result)
        self.assertIn("host all wohnzilla ::/0 reject", result)
        self.assertIn("local all wohnzilla reject", result)
        self.assertEqual(setup.hba_text(result), result)

    def test_modified_managed_hba_is_not_overwritten(self):
        for text in [setup.HBA_BEGIN + "\nbroken", setup.hba_text("").replace("scram-sha-256", "trust"), "host all all 0.0.0.0/0 trust\n" + setup.hba_text("")]:
            with self.subTest(text=text):
                with self.assertRaises(setup.SetupError):
                    setup.hba_text(text)

    def test_database_collisions_and_elevated_roles_are_rejected(self):
        role = {"super": False, "createdb": False, "createrole": False, "replication": False, "bypassrls": False, "login": True, "memberships": 0}
        state = {"role": role, "database_owner": "wohnzilla"}
        with self.assertRaises(setup.SetupError):
            setup.validate_database_state(state, managed=False)
        setup.validate_database_state(state, managed=True)
        for flag in ["super", "createdb", "createrole", "replication", "bypassrls", "memberships"]:
            with self.subTest(flag=flag):
                altered = dict(role)
                altered[flag] = True
                with self.assertRaises(setup.SetupError):
                    setup.validate_database_state({"role": altered, "database_owner": "wohnzilla"}, managed=True)
        with self.assertRaises(setup.SetupError):
            setup.validate_database_state({"role": role, "database_owner": "other"}, managed=True)

    def test_prepare_is_idempotent_and_keeps_private_modes(self):
        with tempfile.TemporaryDirectory() as temporary:
            root = Path(temporary)
            for name in ["etc", "srv", "opt"]:
                (root / name).mkdir()
            database = FakeDatabase()
            owner = (os.getuid(), os.getgid())
            setup.prepare(settings(), root, database, session_owner=owner)
            config = root / "etc/wohnzilla/production.env"
            first = config.read_bytes()
            setup.prepare(settings(), root, database, session_owner=owner)
            self.assertEqual(first, config.read_bytes())
            self.assertEqual(database.passwords[0], database.passwords[1])
            self.assertTrue(database.hba_installed)
            self.assertEqual(stat.S_IMODE(config.stat().st_mode), 0o600)
            self.assertEqual(stat.S_IMODE((root / "srv/wohnzilla/telegram").stat().st_mode), 0o700)

    def test_changed_configuration_and_symlinks_are_rejected(self):
        with tempfile.TemporaryDirectory() as temporary:
            root = Path(temporary)
            for name in ["etc", "srv", "opt"]:
                (root / name).mkdir()
            database = FakeDatabase()
            owner = (os.getuid(), os.getgid())
            setup.prepare(settings(), root, database, session_owner=owner)
            source = settings()
            source["OPENAI_MODEL"] = "changed"
            with self.assertRaises(setup.SetupError):
                setup.prepare(source, root, database, session_owner=owner)
            (root / "link").symlink_to(root / "etc/wohnzilla/production.env")
            with self.assertRaises(setup.SetupError):
                setup.read_private_environment(root / "link")
            config = root / "etc/wohnzilla/production.env"
            config.chmod(0o644)
            with self.assertRaises(setup.SetupError):
                setup.read_private_environment(config)

    def test_sql_string_quotes_special_characters(self):
        self.assertEqual(setup.sql_string("a'b\\c$"), "'a''b\\c$'")

    def test_unicode_separators_survive_environment_round_trip(self):
        source = settings()
        source["OPENAI_API_KEY"] = "left\u2028middle\u0085right"
        values = setup.production_values(source, "password")
        self.assertEqual(setup.parse_environment(setup.environment_text(values)), values)

    def test_hba_conflict_is_rejected_before_database_or_file_changes(self):
        class ConflictingDatabase(FakeDatabase):
            def check_hba(self, directory):
                raise setup.SetupError("Conflicting authentication rules")

            def install_hba(self, directory):
                self.check_hba(directory)

        with tempfile.TemporaryDirectory() as temporary:
            root = Path(temporary)
            for name in ["etc", "srv", "opt"]:
                (root / name).mkdir()
            database = ConflictingDatabase()
            with self.assertRaises(setup.SetupError):
                setup.prepare(settings(), root, database, session_owner=(os.getuid(), os.getgid()))
            self.assertEqual(database.passwords, [])
            self.assertFalse((root / "etc/wohnzilla").exists())

    def test_matching_hba_symlink_is_rejected(self):
        with tempfile.TemporaryDirectory() as temporary:
            root = Path(temporary)
            original = root / "original.conf"
            original.write_text(setup.HBA_BLOCK)
            link = root / "pg_hba.conf"
            link.symlink_to(original)

            class LinkedDatabase(setup.Postgres):
                def query(self, sql):
                    return str(link)

            with self.assertRaises(setup.SetupError):
                LinkedDatabase().install_hba(root)

    def test_database_failure_retains_credentials_for_retry(self):
        class FailingDatabase(FakeDatabase):
            fail = True

            def provision(self, password, state):
                super().provision(password, state)
                if self.fail:
                    raise setup.SetupError("Database creation failed")

        with tempfile.TemporaryDirectory() as temporary:
            root = Path(temporary)
            for name in ["etc", "srv", "opt"]:
                (root / name).mkdir()
            database = FailingDatabase()
            owner = (os.getuid(), os.getgid())
            with self.assertRaises(setup.SetupError):
                setup.prepare(settings(), root, database, session_owner=owner)
            config = root / "etc/wohnzilla/production.env"
            first = config.read_bytes()
            database.fail = False
            setup.prepare(settings(), root, database, session_owner=owner)
            self.assertEqual(first, config.read_bytes())
            self.assertEqual(database.passwords[0], database.passwords[1])


@unittest.skipUnless(os.getenv("SETUP_POSTGRES_CONTAINER"), "set SETUP_POSTGRES_CONTAINER for PostgreSQL checks")
class PostgreSQLTests(unittest.TestCase):
    def test_real_database_password_privileges_and_empty_state(self):
        container = os.environ["SETUP_POSTGRES_CONTAINER"]
        admin = os.getenv("SETUP_POSTGRES_ADMIN", "postgres")
        database = setup.Postgres(["docker", "exec", "-i", "-e", "PGPASSWORD", container, "psql", "-U", admin])
        state = database.inspect()
        setup.validate_database_state(state, managed=False)
        password = "test-'quote\\dollar$-password"
        database.provision(password, state)
        state = database.inspect()
        setup.validate_database_state(state, managed=True)
        database.provision(password, state)
        hba = database.query("SHOW hba_file;")
        original = subprocess.check_output(["docker", "exec", container, "cat", hba], text=True)
        subprocess.run(["docker", "exec", "-i", container, "sh", "-c", 'cat > "$1"', "sh", hba], input=setup.hba_text(original), text=True, check=True)
        self.assertEqual(database.query("SELECT count(*) FROM pg_hba_file_rules WHERE error IS NOT NULL;"), "0")
        before = database.query("SELECT pg_conf_load_time();")
        self.assertEqual(database.query("SELECT pg_reload_conf();"), "t")
        for attempt in range(30):
            if database.query("SELECT pg_conf_load_time();") != before:
                break
        else:
            self.fail("PostgreSQL did not load its access rules")
        database.verify_connection(password)
        with self.assertRaises(setup.SetupError):
            database.verify_connection("wrong-password")
        command = ["docker", "exec", "-i", "-e", "PGPASSWORD=" + password, container, "psql", "-X", "-w", "-h", "127.0.0.1", "-U", "wohnzilla", "-d", "wohnzilla", "-At", "-c"]
        result = subprocess.run(command + ["BEGIN; CREATE TABLE setup_probe (id uuid PRIMARY KEY); ROLLBACK; SELECT count(*) FROM pg_tables WHERE schemaname !~ '^pg_' AND schemaname <> 'information_schema';"], capture_output=True, text=True, timeout=15)
        self.assertEqual(result.returncode, 0)
        self.assertTrue(result.stdout.rstrip().endswith("0"))
        for statement in ["CREATE ROLE should_not_exist", "CREATE DATABASE should_not_exist"]:
            denied = subprocess.run(command + [statement], capture_output=True, text=True, timeout=15)
            self.assertNotEqual(denied.returncode, 0)
        other_database = list(command)
        other_database[other_database.index("wohnzilla", other_database.index("-d"))] = "postgres"
        denied = subprocess.run(other_database + ["SELECT 1"], capture_output=True, text=True, timeout=15)
        self.assertNotEqual(denied.returncode, 0)
        self.assertIn("rejects connection", denied.stderr)
        self.assertEqual(database.query("SELECT current_user;"), admin)

    def test_compose_preserves_literal_environment(self):
        with tempfile.TemporaryDirectory() as temporary:
            file = Path(temporary) / "runtime.env"
            expected = " $VALUE # 'quote' \\path ü "
            file.write_text(setup.environment_text({"OPENAI_API_KEY": expected}))
            environment = dict(os.environ, WOHNZILLA_IMAGE="postgres:18", WOHNZILLA_ENV_FILE=str(file), WOHNZILLA_SESSION_DIR=temporary)
            result = subprocess.run(["docker", "compose", "-f", "compose.production.yaml", "run", "--rm", "--no-deps", "--entrypoint", "/usr/bin/env", "application"], env=environment, capture_output=True, text=True, timeout=30)
            self.assertEqual(result.returncode, 0)
            actual = dict(line.split("=", 1) for line in result.stdout.splitlines() if "=" in line)
            self.assertEqual(actual["OPENAI_API_KEY"], expected)
