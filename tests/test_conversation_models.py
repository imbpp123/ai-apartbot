import unittest

from apartbot.domain.conversation_models import ConversationMessage, ConversationRole


class ConversationMessageTests(unittest.TestCase):
    def test_accepts_roles_and_preserves_content(self):
        for role in ConversationRole:
            for content in (
                "Hello",
                "  Find a flat.  ",
                "First line\nSecond line",
                "Flat in Neukölln",
            ):
                with self.subTest(role=role, content=content):
                    message = ConversationMessage(role=role, content=content)
                    message.validate()
                    self.assertEqual(message.content, content)

    def test_requires_role_enum(self):
        for role in (None, "user", "agent", "assistant", "system", "", 0, True, False, {}, []):
            with self.subTest(role=role):
                with self.assertRaisesRegex(TypeError, "role must be a ConversationRole"):
                    ConversationMessage(role=role, content="Hello")

    def test_requires_string_content(self):
        for content in (None, True, False, 0, 1, 1.5, [], {}, ()):
            with self.subTest(content=content):
                with self.assertRaisesRegex(TypeError, "content must be a string"):
                    ConversationMessage(role=ConversationRole.USER, content=content)

    def test_rejects_empty_and_whitespace_content(self):
        for content in ("", " ", "\t", "\n", "\r\n", " \t\n ", "\u00a0", "\u2003"):
            with self.subTest(content=content):
                with self.assertRaisesRegex(ValueError, "content must not be empty"):
                    ConversationMessage(role=ConversationRole.USER, content=content)

    def test_accepts_valid_edits(self):
        message = ConversationMessage(role=ConversationRole.USER, content="Hello")
        message.role = ConversationRole.AGENT
        message.content = "  What districts?\n"
        message.validate()
        self.assertEqual(message.content, "  What districts?\n")

    def test_rejects_invalid_values_after_edits(self):
        cases = (
            ("role", "user", TypeError),
            ("role", None, TypeError),
            ("content", None, TypeError),
            ("content", "", ValueError),
            ("content", " \n", ValueError),
        )
        for name, value, error in cases:
            with self.subTest(name=name, value=value):
                message = ConversationMessage(role=ConversationRole.USER, content="Hello")
                setattr(message, name, value)
                with self.assertRaises(error):
                    message.validate()
