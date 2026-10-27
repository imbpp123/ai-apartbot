import unittest
from contextlib import chdir
from pathlib import Path
from tempfile import TemporaryDirectory

from apartbot.prompts.loader import PromptLoader


class PromptLoaderTests(unittest.TestCase):
    def test_loads_bundled_prompt_from_another_working_directory(self):
        with TemporaryDirectory() as directory, chdir(directory):
            prompt = PromptLoader().load()
        self.assertTrue(prompt.strip())

    def test_loads_custom_utf8_file_without_changing_content(self):
        with TemporaryDirectory() as directory:
            path = Path(directory) / "custom.txt"
            content = "  Find a flat in Neukölln.\nKeep rent in €.\t\n"
            path.write_text(content, encoding="utf-8")
            self.assertEqual(PromptLoader(path).load(), content)

    def test_accepts_string_path(self):
        with TemporaryDirectory() as directory:
            path = Path(directory) / "custom.txt"
            path.write_text("Use this prompt.", encoding="utf-8")
            self.assertEqual(PromptLoader(str(path)).load(), "Use this prompt.")

    def test_reads_file_again_after_edit(self):
        with TemporaryDirectory() as directory:
            path = Path(directory) / "custom.txt"
            path.write_text("First prompt.", encoding="utf-8")
            loader = PromptLoader(path)
            self.assertEqual(loader.load(), "First prompt.")
            path.write_text("Updated prompt.", encoding="utf-8")
            self.assertEqual(loader.load(), "Updated prompt.")

    def test_missing_file_does_not_fall_back_to_bundled_prompt(self):
        with TemporaryDirectory() as directory:
            path = Path(directory) / "missing.txt"
            with self.assertRaises(FileNotFoundError):
                PromptLoader(path).load()

    def test_rejects_empty_and_whitespace_files(self):
        with TemporaryDirectory() as directory:
            path = Path(directory) / "empty.txt"
            for content in ("", " \t\n", "\u00a0\u2003"):
                with self.subTest(content=content):
                    path.write_text(content, encoding="utf-8")
                    with self.assertRaisesRegex(ValueError, "Model prompt must not be empty"):
                        PromptLoader(path).load()

    def test_rejects_directory_path(self):
        with TemporaryDirectory() as directory:
            with self.assertRaises(IsADirectoryError):
                PromptLoader(directory).load()

    def test_rejects_invalid_utf8(self):
        with TemporaryDirectory() as directory:
            path = Path(directory) / "invalid.txt"
            path.write_bytes(b"\xff")
            with self.assertRaises(UnicodeDecodeError):
                PromptLoader(path).load()
