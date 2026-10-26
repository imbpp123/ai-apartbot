from __future__ import annotations

from asyncio import Task
from dataclasses import dataclass

from apartbot.domain.filters import FilterUpdate


class AssistantError(Exception):
    """A safe error message for the user."""


@dataclass(frozen=True)
class AssistantReply:
    assistant_text: str
    updates: tuple[FilterUpdate, ...]


@dataclass(frozen=True)
class InputEvent:
    text: str | None
    failed: bool = False


@dataclass(frozen=True)
class AssistantEvent:
    generation: int
    task: Task[AssistantReply]


@dataclass(frozen=True)
class SourceEvent:
    message: object


@dataclass(frozen=True)
class SourceEnded:
    failed: bool = False
