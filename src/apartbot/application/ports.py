from __future__ import annotations

from collections.abc import AsyncIterator
from typing import Protocol

from apartbot.application.messages import AssistantReply
from apartbot.domain.conversation import ConversationMessage
from apartbot.domain.filters import ActiveFilter, FilterState, SearchFilter


class FilterRepository(Protocol):
    def read(self) -> FilterState: ...

    def save_draft(self, draft: SearchFilter) -> None: ...

    def activate(self, active: ActiveFilter) -> None: ...


class ConversationRepository(Protocol):
    def read(self) -> tuple[ConversationMessage, ...]: ...

    def append(self, message: ConversationMessage) -> None: ...

    def clear(self) -> None: ...


class FilterAssistant(Protocol):
    async def suggest(
        self, draft: SearchFilter, message: str, last_question: str | None
    ) -> AssistantReply: ...


class MessageSource(Protocol):
    def stream(self) -> AsyncIterator[object]: ...


class UserInterface(Protocol):
    async def read(self) -> str: ...

    def show(self, text: str) -> None: ...

    def error(self, text: str) -> None: ...
