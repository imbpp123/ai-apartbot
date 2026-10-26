from copy import deepcopy

from apartbot.domain.conversation import ConversationMessage


class InMemoryConversationRepository:
    def __init__(self) -> None:
        self._messages: list[ConversationMessage] = []

    def read(self) -> tuple[ConversationMessage, ...]:
        return deepcopy(tuple(self._messages))

    def append(self, message: ConversationMessage) -> None:
        self._messages.append(deepcopy(message))

    def clear(self) -> None:
        self._messages.clear()
