import asyncio
import unittest
from unittest.mock import AsyncMock

from apartbot.adapters.mock_source import MockMessageSource


class MockMessageSourceTests(unittest.IsolatedAsyncioTestCase):
    async def test_first_message_is_immediate_and_remaining_messages_wait(self) -> None:
        sleep = AsyncMock()
        fixtures = [{"message_id": "one"}, {"message_id": "two"}, {"message_id": "three"}]
        stream = MockMessageSource(fixtures=fixtures, sleep=sleep).stream()

        self.assertEqual(await anext(stream), fixtures[0])
        sleep.assert_not_awaited()
        self.assertEqual(await anext(stream), fixtures[1])
        self.assertEqual(await anext(stream), fixtures[2])
        with self.assertRaises(StopAsyncIteration):
            await anext(stream)
        self.assertEqual(sleep.await_args_list, [unittest.mock.call(2), unittest.mock.call(2)])

    async def test_empty_source_does_not_wait(self) -> None:
        sleep = AsyncMock()

        self.assertEqual(
            [message async for message in MockMessageSource(fixtures=[], sleep=sleep).stream()],
            [],
        )
        sleep.assert_not_awaited()

    async def test_invalid_event_is_passed_through_and_does_not_stop_stream(self) -> None:
        fixtures = [None, {"source": "mock", "message_id": "valid"}]
        source = MockMessageSource(fixtures=fixtures, sleep=AsyncMock())

        self.assertEqual([message async for message in source.stream()], fixtures)

    async def test_wait_can_be_cancelled_without_producing_next_message(self) -> None:
        waiting = asyncio.Event()

        async def sleep(seconds: float) -> None:
            waiting.set()
            await asyncio.Event().wait()

        stream = MockMessageSource(fixtures=["first", "second"], sleep=sleep).stream()
        self.assertEqual(await anext(stream), "first")
        next_message = asyncio.create_task(anext(stream))
        await asyncio.wait_for(waiting.wait(), timeout=2)

        next_message.cancel()

        with self.assertRaises(asyncio.CancelledError):
            await next_message
        with self.assertRaises(StopAsyncIteration):
            await anext(stream)

    async def test_packaged_fixtures_have_required_demo_order_and_duplicate(self) -> None:
        sleep = AsyncMock()
        messages = [message async for message in MockMessageSource(sleep=sleep).stream()]

        self.assertEqual(
            [message["message_id"] for message in messages],
            [f"demo-{number:03}" for number in range(1, 8)] + ["demo-001", "demo-008"],
        )
        self.assertEqual(sleep.await_count, 8)
        self.assertEqual(messages[0]["source"], messages[7]["source"])
        self.assertNotEqual(messages[0]["url"], messages[7]["url"])
        for message in messages:
            self.assertEqual(set(message), {"source", "message_id", "text", "url", "listing"})
            self.assertEqual(message["source"], "mock")
            self.assertTrue(message["text"])
        self.assertNotIsInstance(messages[-1]["listing"], dict)

    async def test_packaged_fixtures_cover_required_listing_variants(self) -> None:
        messages = [message async for message in MockMessageSource(sleep=AsyncMock()).stream()]
        first = messages[0]["listing"]
        self.assertEqual(
            first,
            {
                "rental_term": "long_term",
                "rooms": 2.5,
                "warm_rent_cents": 140000,
                "cold_rent_cents": 120000,
                "area_m2": 60,
                "district": "Mitte",
                "is_exchange": False,
            },
        )
        self.assertEqual(messages[1]["listing"]["warm_rent_cents"], 150100)
        self.assertIsNone(messages[2]["listing"]["warm_rent_cents"])
        self.assertEqual(messages[2]["listing"]["cold_rent_cents"], 130000)
        self.assertEqual(messages[3]["listing"]["rooms"], 1.5)
        self.assertTrue(messages[4]["listing"]["is_exchange"])
        self.assertEqual(messages[5]["listing"]["district"], "Pankow")
        self.assertEqual(messages[6]["listing"]["rental_term"], "short_term")
