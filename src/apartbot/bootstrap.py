from openai import AsyncOpenAI

from apartbot.adapters.console import ConsoleUI
from apartbot.adapters.memory_repository import InMemoryFilterRepository
from apartbot.adapters.mock_source import MockMessageSource
from apartbot.adapters.openai_assistant import OpenAIFilterAssistant
from apartbot.application.session import ChatSession
from apartbot.config import Settings


class Application:
    async def run(self, settings: Settings) -> None:
        async with AsyncOpenAI(api_key=settings.api_key, timeout=30.0, max_retries=0) as client:
            async with ConsoleUI() as ui:
                session = ChatSession(
                    ui=ui,
                    assistant=OpenAIFilterAssistant(client=client, model=settings.model),
                    repository=InMemoryFilterRepository(),
                    source=MockMessageSource(),
                )
                await session.run()
