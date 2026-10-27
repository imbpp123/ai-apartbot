import unittest

from apartbot.domain.conversation_models import ConversationMessage, ConversationRole
from apartbot.repository.conversation_repository import ConversationRepository


class ConversationRepositoryTests(unittest.TestCase):
    def test_starts_with_empty_history(self):
        self.assertEqual(ConversationRepository().read(), [])

    def test_keeps_messages_in_append_order(self):
        repository = ConversationRepository()
        messages = [
            ConversationMessage(ConversationRole.USER, "Find a flat."),
            ConversationMessage(ConversationRole.USER, "Up to 1000 euros."),
            ConversationMessage(ConversationRole.AGENT, "What districts?"),
            ConversationMessage(ConversationRole.USER, "Mitte."),
        ]
        for message in messages:
            repository.append(message)
        self.assertEqual(repository.read(), messages)

    def test_saves_independent_copy_of_input_message(self):
        repository = ConversationRepository()
        message = ConversationMessage(ConversationRole.USER, "Find a flat.")
        repository.append(message)
        message.role = ConversationRole.AGENT
        message.content = "Changed"
        self.assertEqual(
            repository.read(), [ConversationMessage(ConversationRole.USER, "Find a flat.")]
        )

    def test_preserves_content_exactly(self):
        repository = ConversationRepository()
        content = "  A flat in Neukölln\nUp to €1000.\t"
        repository.append(ConversationMessage(ConversationRole.USER, content))
        self.assertEqual(repository.read(), [ConversationMessage(ConversationRole.USER, content)])

    def test_same_input_message_can_be_appended_with_new_values(self):
        repository = ConversationRepository()
        message = ConversationMessage(ConversationRole.USER, "Hello")
        repository.append(message)
        message.role = ConversationRole.AGENT
        message.content = "What districts?"
        repository.append(message)
        message.content = "Not saved"
        self.assertEqual(
            repository.read(),
            [
                ConversationMessage(ConversationRole.USER, "Hello"),
                ConversationMessage(ConversationRole.AGENT, "What districts?"),
            ],
        )

    def test_keeps_repeated_messages_independent(self):
        repository = ConversationRepository()
        message = ConversationMessage(ConversationRole.USER, "Yes")
        repository.append(message)
        repository.append(message)
        result = repository.read()
        self.assertEqual(result, [message, message])
        result[0].content = "Changed"
        self.assertEqual(result[1].content, "Yes")
        self.assertEqual(repository.read(), [message, message])

    def test_returns_independent_history_list(self):
        repository = ConversationRepository()
        message = ConversationMessage(ConversationRole.USER, "Hello")
        repository.append(message)
        result = repository.read()
        result.clear()
        result.append(ConversationMessage(ConversationRole.AGENT, "Changed"))
        self.assertEqual(repository.read(), [message])

    def test_returns_independent_messages(self):
        repository = ConversationRepository()
        message = ConversationMessage(ConversationRole.USER, "Hello")
        repository.append(message)
        result = repository.read()
        result[0].role = ConversationRole.AGENT
        result[0].content = "Changed"
        self.assertEqual(repository.read(), [message])

    def test_later_appends_do_not_change_previous_reads(self):
        repository = ConversationRepository()
        first = ConversationMessage(ConversationRole.USER, "Hello")
        second = ConversationMessage(ConversationRole.AGENT, "What districts?")
        repository.append(first)
        history = repository.read()
        repository.append(second)
        self.assertEqual(history, [first])
        self.assertEqual(repository.read(), [first, second])

    def test_repository_instances_have_independent_history(self):
        first = ConversationRepository()
        second = ConversationRepository()
        first_message = ConversationMessage(ConversationRole.USER, "Hello")
        second_message = ConversationMessage(ConversationRole.AGENT, "What districts?")
        first.append(first_message)
        self.assertEqual(second.read(), [])
        second.append(second_message)
        self.assertEqual(first.read(), [first_message])
        self.assertEqual(second.read(), [second_message])

    def test_rejects_wrong_input_types_without_changing_history(self):
        for value in (None, {}, [], "Hello", False, 0, ConversationRole.USER):
            with self.subTest(value=value):
                repository = ConversationRepository()
                previous = ConversationMessage(ConversationRole.USER, "Hello")
                repository.append(previous)
                with self.assertRaisesRegex(TypeError, "message must be a ConversationMessage"):
                    repository.append(value)
                self.assertEqual(repository.read(), [previous])

    def test_rejects_invalid_edited_messages_without_changing_history(self):
        cases = (
            ("role", "system", TypeError),
            ("content", None, TypeError),
            ("content", "", ValueError),
            ("content", "\t", ValueError),
        )
        for name, value, error in cases:
            with self.subTest(name=name, value=value):
                repository = ConversationRepository()
                previous = ConversationMessage(ConversationRole.USER, "Hello")
                repository.append(previous)
                message = ConversationMessage(ConversationRole.AGENT, "What districts?")
                setattr(message, name, value)
                with self.assertRaises(error):
                    repository.append(message)
                self.assertEqual(repository.read(), [previous])
                next_message = ConversationMessage(ConversationRole.AGENT, "Try again")
                repository.append(next_message)
                self.assertEqual(repository.read(), [previous, next_message])

    def test_failed_first_append_keeps_empty_history(self):
        repository = ConversationRepository()
        message = ConversationMessage(ConversationRole.USER, "Hello")
        message.content = " "
        with self.assertRaises(ValueError):
            repository.append(message)
        self.assertEqual(repository.read(), [])
