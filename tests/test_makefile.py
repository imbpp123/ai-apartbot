import json
import os
import shutil
import subprocess
import sys
import tempfile
import unittest
from pathlib import Path


@unittest.skipUnless(shutil.which("make"), "make is required")
class MakefileTests(unittest.TestCase):
    def setUp(self):
        self.directory = tempfile.TemporaryDirectory()
        self.addCleanup(self.directory.cleanup)
        self.root = Path(self.directory.name)
        project = Path(__file__).resolve().parents[1]
        for name in ("Makefile", ".env.example"):
            shutil.copyfile(project / name, self.root / name)
        executable = self.root / ".venv/bin/python"
        executable.parent.mkdir(parents=True)
        executable.write_text(
            f"#!{sys.executable}\n"
            "import json, os, sys\n"
            "print(json.dumps({'args': sys.argv[1:], "
            "'key': os.environ.get('OPENAI_API_KEY'), "
            "'model': os.environ.get('OPENAI_MODEL')}))\n"
        )
        executable.chmod(0o755)

    def run_make(self, *arguments):
        environ = os.environ.copy()
        for name in ("MAKEFLAGS", "MFLAGS", "MAKELEVEL", "OPENAI_API_KEY", "OPENAI_MODEL"):
            environ.pop(name, None)
        environ.update(OPENAI_API_KEY="shell-key", OPENAI_MODEL="shell-model")
        return subprocess.run(
            ["make", "--no-print-directory", *arguments],
            cwd=self.root,
            env=environ,
            text=True,
            capture_output=True,
            timeout=10,
        )

    def test_env_copies_template_with_private_permissions_and_preserves_existing_file(self):
        result = self.run_make("env")
        self.assertEqual(0, result.returncode, result.stderr)
        env_file = self.root / ".env"
        self.assertEqual((self.root / ".env.example").read_text(), env_file.read_text())
        self.assertEqual(0o600, env_file.stat().st_mode & 0o777)
        env_file.write_text("OPENAI_API_KEY='existing-key'\n")
        result = self.run_make("env")
        self.assertEqual(0, result.returncode, result.stderr)
        self.assertEqual("OPENAI_API_KEY='existing-key'\n", env_file.read_text())

    def test_run_and_chat_load_quoted_values_and_override_environment(self):
        key = "test $key # with spaces"
        (self.root / ".env").write_text(f"OPENAI_API_KEY='{key}'\nOPENAI_MODEL='file-model'\n")
        for target in ("run", "chat"):
            with self.subTest(target=target):
                result = self.run_make(target)
                self.assertEqual(0, result.returncode, result.stderr)
                self.assertEqual(
                    {"args": ["-m", "apartbot", "chat"], "key": key, "model": "file-model"},
                    json.loads(result.stdout),
                )

    def test_run_uses_process_environment_without_env_file(self):
        result = self.run_make("run")
        self.assertEqual(0, result.returncode, result.stderr)
        self.assertEqual(
            {"args": ["-m", "apartbot", "chat"], "key": "shell-key", "model": "shell-model"},
            json.loads(result.stdout),
        )

    def test_invalid_env_stops_before_starting_application(self):
        (self.root / ".env").write_text("OPENAI_API_KEY='unclosed\n")
        result = self.run_make("run")
        self.assertNotEqual(0, result.returncode)
        self.assertEqual("", result.stdout)

    def test_help_and_checks_do_not_load_env(self):
        (self.root / ".env").write_text("exit 99\n")
        for target in ((), ("check",), ("coverage",), ("format",)):
            with self.subTest(target=target):
                result = self.run_make(*target)
                self.assertEqual(0, result.returncode, result.stderr)

    def test_application_failure_is_reported_by_make(self):
        executable = self.root / ".venv/bin/python"
        with executable.open("a") as script:
            script.write("sys.exit(7)\n")
        result = self.run_make("run")
        self.assertNotEqual(0, result.returncode)
        self.assertIn("Error 7", result.stderr)

    def test_setup_installs_dependencies_in_existing_venv_and_creates_env(self):
        result = self.run_make("setup")
        self.assertEqual(0, result.returncode, result.stderr)
        output = [json.loads(line) for line in result.stdout.splitlines() if line.startswith("{")]
        self.assertEqual([["-m", "pip", "install", "-e", ".[dev]"]], [v["args"] for v in output])
        self.assertEqual((self.root / ".env.example").read_text(), (self.root / ".env").read_text())
