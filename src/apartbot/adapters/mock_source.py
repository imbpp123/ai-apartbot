from __future__ import annotations

import asyncio
import json
from collections.abc import AsyncIterator, Awaitable, Callable, Sequence
from importlib.resources import files


class MockMessageSource:
    def __init__(
        self,
        fixtures: Sequence[object] | None = None,
        sleep: Callable[[float], Awaitable[None]] = asyncio.sleep,
    ) -> None:
        self._messages = tuple(fixtures) if fixtures is not None else self._load_messages()
        self._sleep = sleep

    async def stream(self) -> AsyncIterator[object]:
        for index, message in enumerate(self._messages):
            if index:
                await self._sleep(2)
            yield message

    @staticmethod
    def _load_messages() -> tuple[object, ...]:
        resource = files("apartbot.adapters").joinpath("fixtures/messages.json")
        return tuple(json.loads(resource.read_text(encoding="utf-8")))
