import unittest

from apartbot.domain.conversation import ConversationMessage, ConversationRole
from apartbot.repository.in_memory_conversation_repository import InMemoryConversationRepository


class ConversationRepositoryTests(unittest.TestCase):
    def test_new_repository_has_empty_history(self):
        self.assertEqual((), InMemoryConversationRepository().read())

    def test_append_preserves_messages_and_their_order(self):
        repository = InMemoryConversationRepository()
        messages = (
            ConversationMessage(ConversationRole.USER, "Ищу квартиру"),
            ConversationMessage(ConversationRole.ASSISTANT, "Какой бюджет?"),
            ConversationMessage(ConversationRole.USER, "  До 1500 евро\nWarm  "),
        )
        for message in messages:
            repository.append(message)
        self.assertEqual(messages, repository.read())

    def test_instances_keep_independent_histories(self):
        first = InMemoryConversationRepository()
        second = InMemoryConversationRepository()
        first_message = ConversationMessage(ConversationRole.USER, "First request")
        second_message = ConversationMessage(ConversationRole.USER, "Second request")
        first.append(first_message)
        self.assertEqual((), second.read())
        second.append(second_message)
        self.assertEqual((first_message,), first.read())
        self.assertEqual((second_message,), second.read())
        first.clear()
        self.assertEqual((second_message,), second.read())

    def test_append_copies_the_message(self):
        repository = InMemoryConversationRepository()
        message = ConversationMessage(ConversationRole.USER, "Original")
        repository.append(message)
        message.role = ConversationRole.ASSISTANT
        message.content = "Changed"
        self.assertEqual(
            (ConversationMessage(ConversationRole.USER, "Original"),), repository.read()
        )

    def test_read_returns_independent_message_copies(self):
        repository = InMemoryConversationRepository()
        first = ConversationMessage(ConversationRole.USER, "Original")
        second = ConversationMessage(ConversationRole.ASSISTANT, "Reply")
        repository.append(first)
        snapshot = repository.read()

        self.assertIsInstance(snapshot, tuple)
        snapshot[0].content = "Changed"
        snapshot[0].role = ConversationRole.ASSISTANT
        self.assertEqual((first,), repository.read())
        edited = (ConversationMessage(ConversationRole.ASSISTANT, "Changed"),)
        repository.append(second)
        self.assertEqual(edited, snapshot)
        self.assertEqual((first, second), repository.read())
        repository.clear()
        self.assertEqual(edited, snapshot)
        self.assertEqual((), repository.read())

    def test_appending_the_same_message_keeps_entries_independent(self):
        repository = InMemoryConversationRepository()
        message = ConversationMessage(ConversationRole.USER, "Original")
        repository.append(message)
        repository.append(message)
        snapshot = repository.read()
        snapshot[0].content = "Changed"
        self.assertEqual("Original", snapshot[1].content)
        self.assertEqual((message, message), repository.read())

    def test_clear_allows_a_new_conversation_and_can_be_repeated(self):
        repository = InMemoryConversationRepository()
        repository.clear()
        repository.append(ConversationMessage(ConversationRole.USER, "Old request"))
        repository.append(ConversationMessage(ConversationRole.ASSISTANT, "Old reply"))
        repository.clear()
        repository.clear()
        self.assertEqual((), repository.read())
        new_message = ConversationMessage(ConversationRole.USER, "New request")
        repository.append(new_message)
        self.assertEqual((new_message,), repository.read())
