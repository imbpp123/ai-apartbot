import os
import unittest
from contextlib import redirect_stderr, redirect_stdout
from io import StringIO
from unittest.mock import patch

from apartbot.__main__ import main


class CliTests(unittest.TestCase):
    def test_missing_key_fails_before_creating_sdk(self):
        output = StringIO()
        with patch.dict(os.environ, {}, clear=True), patch("apartbot.__main__.OpenAI") as sdk:
            with redirect_stderr(output):
                self.assertEqual(main(["chat"]), 1)
        sdk.assert_not_called()
        self.assertIn("Set OPENAI_API_KEY", output.getvalue())

    def test_missing_model_has_no_default(self):
        output = StringIO()
        with patch.dict(os.environ, {"OPENAI_API_KEY": "test-key"}, clear=True):
            with redirect_stderr(output):
                self.assertEqual(main([]), 1)
        self.assertIn("Set OPENAI_MODEL", output.getvalue())

    def test_help_does_not_require_configuration(self):
        with patch.dict(os.environ, {}, clear=True), redirect_stdout(StringIO()) as output:
            with self.assertRaises(SystemExit) as error:
                main(["--help"])
        self.assertEqual(error.exception.code, 0)
        self.assertIn("Berlin apartment filter", output.getvalue())

    def test_wires_session_and_closes_sdk(self):
        with patch.dict(os.environ, {"OPENAI_API_KEY": "test-key", "OPENAI_MODEL": "test-model"}):
            with patch("apartbot.__main__.OpenAI") as sdk:
                with patch("apartbot.__main__.ModelClient") as model:
                    with patch("apartbot.__main__.ChatSession") as session:
                        self.assertEqual(main(["chat"]), 0)
        sdk.assert_called_once_with(api_key="test-key", timeout=30.0, max_retries=0)
        model.assert_called_once_with("test-model", sdk.return_value.__enter__.return_value)
        session.return_value.run.assert_called_once_with()
        sdk.return_value.__exit__.assert_called_once()

    def test_real_console_exits_on_eof_without_an_api_call(self):
        output = StringIO()
        with patch.dict(os.environ, {"OPENAI_API_KEY": "test-key", "OPENAI_MODEL": "test-model"}):
            with patch("apartbot.__main__.OpenAI") as sdk:
                with patch("builtins.input", side_effect=EOFError), redirect_stdout(output):
                    self.assertEqual(main(["chat"]), 0)
        sdk.return_value.__enter__.return_value.responses.create.assert_not_called()
        self.assertIn("Goodbye.", output.getvalue())

    def test_prompt_load_failure_is_reported_without_starting_session(self):
        output = StringIO()
        with patch.dict(os.environ, {"OPENAI_API_KEY": "test-key", "OPENAI_MODEL": "test-model"}):
            with patch("apartbot.__main__.OpenAI"):
                with patch(
                    "apartbot.__main__.ModelClient", side_effect=FileNotFoundError("Prompt missing")
                ):
                    with redirect_stderr(output):
                        self.assertEqual(main([]), 1)
        self.assertIn("Prompt missing", output.getvalue())
