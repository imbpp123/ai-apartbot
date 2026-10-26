from copy import deepcopy

from apartbot.domain.conversation_models import ConversationMessage


class ConversationRepository:
    def __init__(self) -> None:
        self._messages: list[ConversationMessage] = []

    def append(self, message: ConversationMessage) -> None:
        if not isinstance(message, ConversationMessage):
            raise TypeError("message must be a ConversationMessage")
        copied_message = deepcopy(message)
        copied_message.validate()
        self._messages.append(copied_message)

    def read(self) -> list[ConversationMessage]:
        return deepcopy(self._messages)
