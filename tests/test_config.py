import os
import unittest
from dataclasses import FrozenInstanceError
from unittest.mock import patch

from apartbot.config import ConfigurationError, Settings


class SettingsTest(unittest.TestCase):
    def test_reads_explicit_values_and_trims_whitespace(self) -> None:
        settings = Settings.from_env(
            {"OPENAI_API_KEY": " private-key ", "OPENAI_MODEL": " chosen-model "}
        )

        self.assertEqual(settings.api_key, "private-key")
        self.assertEqual(settings.model, "chosen-model")
        self.assertNotIn("private-key", repr(settings))
        with self.assertRaises(FrozenInstanceError):
            settings.model = "another-model"

    def test_reads_process_environment_when_mapping_is_absent(self) -> None:
        with patch.dict(
            os.environ, {"OPENAI_API_KEY": "private-key", "OPENAI_MODEL": "chosen-model"}
        ):
            settings = Settings.from_env()

        self.assertEqual(settings.api_key, "private-key")
        self.assertEqual(settings.model, "chosen-model")

    def test_requires_each_setting_without_default_model(self) -> None:
        cases = (
            ({}, ("OPENAI_API_KEY", "OPENAI_MODEL")),
            ({"OPENAI_API_KEY": "private-key"}, ("OPENAI_MODEL",)),
            ({"OPENAI_MODEL": "chosen-model"}, ("OPENAI_API_KEY",)),
            (
                {"OPENAI_API_KEY": " \t", "OPENAI_MODEL": " \n"},
                ("OPENAI_API_KEY", "OPENAI_MODEL"),
            ),
        )
        for values, missing in cases:
            with self.subTest(values=values):
                with self.assertRaises(ConfigurationError) as caught:
                    Settings.from_env(values)
                for name in missing:
                    self.assertIn(name, str(caught.exception))
                self.assertNotIn("private-key", str(caught.exception))

    def test_empty_mapping_does_not_fall_back_to_process_environment(self) -> None:
        with patch.dict(
            os.environ, {"OPENAI_API_KEY": "private-key", "OPENAI_MODEL": "chosen-model"}
        ):
            with self.assertRaises(ConfigurationError):
                Settings.from_env({})
