from dataclasses import dataclass
from enum import StrEnum


class ConversationRole(StrEnum):
    USER = "user"
    AGENT = "agent"


@dataclass
class ConversationMessage:
    role: ConversationRole
    content: str

    def __post_init__(self) -> None:
        self.validate()

    def validate(self) -> None:
        if not isinstance(self.role, ConversationRole):
            raise TypeError("role must be a ConversationRole")
        if not isinstance(self.content, str):
            raise TypeError("content must be a string")
        if not self.content.strip():
            raise ValueError("content must not be empty or contain only whitespace")
