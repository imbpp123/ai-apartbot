from openai import AsyncOpenAI

from apartbot.adapters.console import ConsoleUI
from apartbot.adapters.mock_source import MockMessageSource
from apartbot.adapters.openai_assistant import OpenAIFilterAssistant
from apartbot.application.session import ChatSession
from apartbot.config import Settings
from apartbot.repository.in_memory_conversation_repository import InMemoryConversationRepository
from apartbot.repository.in_memory_filter_repository import InMemoryFilterRepository


class Application:
    async def run(self, settings: Settings) -> None:
        async with AsyncOpenAI(api_key=settings.api_key, timeout=30.0, max_retries=0) as client:
            async with ConsoleUI() as ui:
                session = ChatSession(
                    ui=ui,
                    assistant=OpenAIFilterAssistant(client=client, model=settings.model),
                    repository=InMemoryFilterRepository(),
                    source=MockMessageSource(),
                    conversation_repository=InMemoryConversationRepository(),
                )
                await session.run()
