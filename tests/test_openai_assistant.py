import asyncio
import json
import unittest
from decimal import Decimal
from types import SimpleNamespace
from unittest.mock import AsyncMock, patch

import httpx
from openai import (
    APIConnectionError,
    APIError,
    APIStatusError,
    APITimeoutError,
    AsyncOpenAI,
    AuthenticationError,
    BadRequestError,
    NotFoundError,
    PermissionDeniedError,
    RateLimitError,
)

from apartbot.adapters.openai_assistant import OpenAIFilterAssistant
from apartbot.application.messages import AssistantError
from apartbot.domain.filters import (
    DISTRICTS,
    FIELDS,
    FilterUpdate,
    FilterValue,
    NumericRange,
    PriceRange,
    SearchFilter,
)


class OpenAIFilterAssistantTest(unittest.IsolatedAsyncioTestCase):
    def setUp(self) -> None:
        self.create = AsyncMock()
        self.client = SimpleNamespace(responses=SimpleNamespace(create=self.create))
        self.assistant = OpenAIFilterAssistant(self.client, "chosen-model")
        self.create.return_value = self._response(
            {"assistant_text": "Уточните район.", "updates": []}
        )

    @staticmethod
    def _response(reply: object = None, *, text: str | None = None) -> SimpleNamespace:
        return SimpleNamespace(
            status="completed",
            output=[],
            output_text=json.dumps(reply, ensure_ascii=False) if text is None else text,
        )

    async def test_sends_only_bounded_context_and_strict_response_format(self) -> None:
        draft = SearchFilter(rooms=FilterValue("value", NumericRange(Decimal("2.5"), None)))

        result = await self.assistant.suggest(draft, "Подними бюджет до 1500.", "Warm или Kalt?")

        self.assertEqual(result.assistant_text, "Уточните район.")
        self.assertEqual(result.updates, ())
        request = self.create.call_args.kwargs
        self.assertEqual(request["model"], "chosen-model")
        self.assertEqual(request["max_output_tokens"], 1500)
        self.assertEqual(request["timeout"], 30)
        self.assertIs(request["store"], False)
        self.assertEqual(
            json.loads(request["input"]),
            {
                "draft": draft.to_dict(),
                "last_question": "Warm или Kalt?",
                "message": "Подними бюджет до 1500.",
            },
        )
        self.assertEqual(
            set(request),
            {"model", "instructions", "input", "text", "max_output_tokens", "store", "timeout"},
        )
        self.assertIn("/confirm", request["instructions"])
        self.assertIn("kind null", request["instructions"])
        for district in DISTRICTS:
            self.assertIn(district, request["instructions"])
        format_ = request["text"]["format"]
        self.assertEqual(format_["type"], "json_schema")
        self.assertIs(format_["strict"], True)
        schema = format_["schema"]
        self.assertEqual(schema["type"], "object")
        self.assertNotIn("anyOf", schema)
        variants = schema["properties"]["updates"]["items"]["anyOf"]
        self.assertEqual(len(variants), 2 * len(FIELDS))
        for field in FIELDS:
            values = [item for item in variants if item["properties"]["field"]["enum"] == [field]]
            self.assertEqual(len(values), 2)
            empty = next(
                item for item in values if item["properties"]["state"]["enum"] != ["value"]
            )
            typed = next(
                item for item in values if item["properties"]["state"]["enum"] == ["value"]
            )
            self.assertEqual(empty["properties"]["state"]["enum"], ["unknown", "any"])
            self.assertEqual(empty["properties"]["value"], {"type": "null"})
            value_schema = typed["properties"]["value"]
            if field in ("rooms", "area"):
                self.assertEqual(value_schema["properties"]["min"]["type"], ["number", "null"])
                self.assertEqual(value_schema["properties"]["max"]["type"], ["number", "null"])
            elif field == "price":
                self.assertEqual(
                    value_schema["properties"]["min_cents"]["type"], ["integer", "null"]
                )
                self.assertEqual(value_schema["properties"]["kind"]["enum"], ["warm", "cold", None])
            elif field == "districts":
                self.assertEqual(value_schema["items"]["enum"], list(DISTRICTS))
        self._assert_strict_objects(schema)

    def _assert_strict_objects(self, node: object) -> None:
        if isinstance(node, dict):
            if node.get("type") == "object":
                self.assertIs(node["additionalProperties"], False)
                self.assertEqual(set(node["required"]), set(node["properties"]))
            for value in node.values():
                self._assert_strict_objects(value)
        elif isinstance(node, list):
            for value in node:
                self._assert_strict_objects(value)

    async def test_parses_typed_updates_and_exact_decimal_values(self) -> None:
        self.create.return_value = self._response(
            text="""{
              "assistant_text": "  Warm или Kalt?  ",
              "updates": [
                {"field": "rental_term", "state": "value", "value": "long_term"},
                {"field": "rooms", "state": "value", "value": {"min": 2.123456789123456789, "max": 3}},
                {"field": "price", "state": "value", "value": {"min_cents": null, "max_cents": 150000, "kind": null}},
                {"field": "area", "state": "value", "value": {"min": null, "max": 60.5}},
                {"field": "districts", "state": "value", "value": ["Mitte", "Pankow"]},
                {"field": "exchange", "state": "value", "value": "exclude"}
              ]
            }"""
        )

        result = await self.assistant.suggest(SearchFilter(), "Мой запрос", None)

        self.assertEqual(result.assistant_text, "Warm или Kalt?")
        self.assertEqual(
            result.updates,
            (
                FilterUpdate("rental_term", "value", "long_term"),
                FilterUpdate(
                    "rooms", "value", NumericRange(Decimal("2.123456789123456789"), Decimal("3"))
                ),
                FilterUpdate("price", "value", PriceRange(None, 150000, None)),
                FilterUpdate("area", "value", NumericRange(None, Decimal("60.5"))),
                FilterUpdate("districts", "value", ("Mitte", "Pankow")),
                FilterUpdate("exchange", "value", "exclude"),
            ),
        )

    async def test_accepts_explicit_any_and_unknown_without_values(self) -> None:
        self.create.return_value = self._response(
            {
                "assistant_text": "Ограничение снято.",
                "updates": [
                    {"field": "area", "state": "any", "value": None},
                    {"field": "rooms", "state": "unknown", "value": None},
                ],
            }
        )

        result = await self.assistant.suggest(SearchFilter(), "Площадь неважна.", None)

        self.assertEqual(
            result.updates, (FilterUpdate("area", "any"), FilterUpdate("rooms", "unknown"))
        )

    async def test_rejects_malformed_json_and_wrong_shapes(self) -> None:
        invalid = [
            "",
            "not json",
            "[]",
            "null",
            '{"assistant_text":"Ответ","assistant_text":"Другой","updates":[]}',
            '{"assistant_text":"Ответ","updates":[],"ready":true}',
            '{"assistant_text":"Ответ"}',
            '{"assistant_text":null,"updates":[]}',
            '{"assistant_text":" ","updates":[]}',
            '{"assistant_text":"Ответ","updates":null}',
            '{"assistant_text":"Ответ","updates":[null]}',
            '{"assistant_text":"Ответ","updates":[{"field":"rooms","state":"value","value":{"min":NaN,"max":null}}]}',
        ]
        for text in invalid:
            with self.subTest(text=text):
                self.create.return_value = self._response(text=text)
                with self.assertRaisesRegex(AssistantError, "неверный формат"):
                    await self.assistant.suggest(SearchFilter(), "Ввод", None)

    async def test_rejects_wrong_field_types_without_coercion(self) -> None:
        invalid = [
            {"field": "balcony", "state": "any", "value": None},
            {"field": ["rooms"], "state": "any", "value": None},
            {"field": "rooms", "state": "invalid", "value": None},
            {"field": "rooms", "state": "any", "value": {"min": 2, "max": None}},
            {"field": "rooms", "state": "unknown", "value": 2},
            {"field": "rooms", "state": "value", "value": {"min": "2", "max": None}},
            {"field": "rooms", "state": "value", "value": {"min": True, "max": None}},
            {"field": "rooms", "state": "value", "value": {"min": 2}},
            {"field": "rooms", "state": "value", "value": {"min": 2, "max": None, "unit": "rooms"}},
            {
                "field": "price",
                "state": "value",
                "value": {"min_cents": None, "max_cents": 1.5, "kind": "warm"},
            },
            {
                "field": "price",
                "state": "value",
                "value": {"min_cents": None, "max_cents": True, "kind": "warm"},
            },
            {
                "field": "price",
                "state": "value",
                "value": {"min_cents": None, "max_cents": 100, "kind": "hot"},
            },
            {"field": "rental_term", "state": "value", "value": "forever"},
            {"field": "exchange", "state": "value", "value": True},
            {"field": "districts", "state": "value", "value": ["Neukölln"]},
            {"field": "districts", "state": "value", "value": "Mitte"},
            {"field": "districts", "state": "value", "value": [4]},
            {"field": "area", "state": "value", "value": None},
            {"field": "area", "state": "any"},
        ]
        for update in invalid:
            with self.subTest(update=update):
                self.create.return_value = self._response(
                    {"assistant_text": "Ответ", "updates": [update]}
                )
                with self.assertRaisesRegex(AssistantError, "неверный формат"):
                    await self.assistant.suggest(SearchFilter(), "Ввод", None)

    async def test_rejects_repeated_fields_as_one_invalid_response(self) -> None:
        self.create.return_value = self._response(
            {
                "assistant_text": "Ответ",
                "updates": [
                    {"field": "rooms", "state": "any", "value": None},
                    {"field": "rooms", "state": "unknown", "value": None},
                ],
            }
        )
        with self.assertRaisesRegex(AssistantError, "неверный формат"):
            await self.assistant.suggest(SearchFilter(), "Ввод", None)

    async def test_refusal_and_incomplete_output_are_not_parsed(self) -> None:
        for status in ("incomplete", "failed", "cancelled", "in_progress"):
            with self.subTest(status=status):
                self.create.return_value = SimpleNamespace(status=status, output_text="not json")
                with self.assertRaisesRegex(AssistantError, "не завершён"):
                    await self.assistant.suggest(SearchFilter(), "Ввод", None)
        response = self._response(text="not json")
        response.output = [
            SimpleNamespace(type="reasoning"),
            SimpleNamespace(
                type="message",
                content=[SimpleNamespace(type="refusal", refusal="private-key in raw response")],
            ),
        ]
        self.create.return_value = response
        with self.assertRaisesRegex(AssistantError, "отказался") as caught:
            await self.assistant.suggest(SearchFilter(), "Ввод", None)
        self.assertNotIn("private-key", str(caught.exception))

    async def test_api_errors_are_safe_and_never_retried(self) -> None:
        request = httpx.Request("POST", "https://api.openai.com/v1/responses")
        response = httpx.Response(500, request=request)
        errors = (
            (APITimeoutError(request=request), "30 секунд"),
            (TimeoutError("private-key"), "30 секунд"),
            (RateLimitError("private-key", response=response, body=None), "Лимит"),
            (AuthenticationError("private-key", response=response, body=None), "Нет доступа"),
            (PermissionDeniedError("private-key", response=response, body=None), "Нет доступа"),
            (BadRequestError("private-key", response=response, body=None), "конфигурации"),
            (NotFoundError("private-key", response=response, body=None), "конфигурации"),
            (APIConnectionError(message="private-key", request=request), "связаться"),
            (APIStatusError("private-key", response=response, body=None), "Ошибка OpenAI"),
            (APIError("private-key", request=request, body=None), "Ошибка OpenAI"),
        )
        for error, message in errors:
            with self.subTest(error=type(error).__name__):
                self.create.reset_mock()
                self.create.side_effect = error
                with self.assertRaisesRegex(AssistantError, message) as caught:
                    await self.assistant.suggest(SearchFilter(), "Ввод", None)
                self.assertNotIn("private-key", str(caught.exception))
                self.create.assert_awaited_once()

    async def test_total_timeout_cancels_network_request(self) -> None:
        cancelled = asyncio.Event()

        async def wait_forever(**kwargs: object) -> None:
            try:
                await asyncio.Event().wait()
            finally:
                cancelled.set()

        self.create.side_effect = wait_forever
        with patch("apartbot.adapters.openai_assistant.REQUEST_TIMEOUT_SECONDS", 0.001):
            with self.assertRaisesRegex(AssistantError, "30 секунд"):
                await self.assistant.suggest(SearchFilter(), "Ввод", None)
        self.assertTrue(cancelled.is_set())
        self.create.assert_awaited_once()

    async def test_session_cancellation_is_not_changed_into_an_api_error(self) -> None:
        self.create.side_effect = asyncio.CancelledError
        with self.assertRaises(asyncio.CancelledError):
            await self.assistant.suggest(SearchFilter(), "Ввод", None)

    async def test_real_sdk_serializes_request_and_parses_response_without_retries(self) -> None:
        reply = {
            "assistant_text": "Площадь не ограничена.",
            "updates": [{"field": "area", "state": "any", "value": None}],
        }
        completed = {
            "id": "resp_test",
            "created_at": 0,
            "model": "chosen-model",
            "object": "response",
            "status": "completed",
            "parallel_tool_calls": False,
            "tool_choice": "auto",
            "tools": [],
            "output": [
                {
                    "id": "msg_test",
                    "type": "message",
                    "role": "assistant",
                    "status": "completed",
                    "content": [
                        {
                            "type": "output_text",
                            "text": json.dumps(reply, ensure_ascii=False),
                            "annotations": [],
                        }
                    ],
                }
            ],
        }
        for status in (200, 429):
            with self.subTest(status=status):
                requests = []

                def respond(
                    request: httpx.Request,
                    *,
                    response_status: int = status,
                    sent: list[httpx.Request] = requests,
                ) -> httpx.Response:
                    sent.append(request)
                    body = (
                        completed
                        if response_status == 200
                        else {"error": {"message": "Rate limited"}}
                    )
                    return httpx.Response(response_status, json=body)

                http_client = httpx.AsyncClient(transport=httpx.MockTransport(respond))
                async with AsyncOpenAI(
                    api_key="test-key",
                    base_url="https://api.openai.com/v1",
                    max_retries=0,
                    http_client=http_client,
                ) as client:
                    assistant = OpenAIFilterAssistant(client, "chosen-model")
                    if status == 200:
                        result = await assistant.suggest(SearchFilter(), "Площадь неважна.", None)
                        self.assertEqual(result.assistant_text, reply["assistant_text"])
                        self.assertEqual(result.updates, (FilterUpdate("area", "any"),))
                    else:
                        with self.assertRaisesRegex(AssistantError, "Лимит"):
                            await assistant.suggest(SearchFilter(), "Ввод", None)

                self.assertEqual(len(requests), 1)
                request = requests[0]
                self.assertEqual(request.method, "POST")
                self.assertEqual(request.url.path, "/v1/responses")
                body = json.loads(request.content)
                self.assertEqual(body["model"], "chosen-model")
                self.assertEqual(body["max_output_tokens"], 1500)
                self.assertIs(body["store"], False)
                self.assertEqual(body["text"]["format"]["type"], "json_schema")
                self.assertIs(body["text"]["format"]["strict"], True)
                self.assertNotIn("tools", body)
                self.assertNotIn("previous_response_id", body)
