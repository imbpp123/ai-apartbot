import json
import unittest
from collections import deque
from unittest.mock import Mock

import httpx
from openai import OpenAI

from apartbot.adapters.model_client import ModelClient, ModelClientError
from apartbot.domain.conversation_models import ConversationMessage, ConversationRole
from apartbot.service.tool_definitions import TOOLS


class ModelClientTests(unittest.TestCase):
    def setUp(self):
        self.requests = []
        self.history = [ConversationMessage(ConversationRole.USER, "Find a flat.")]

    @staticmethod
    def _message(text="What districts?"):
        return {
            "type": "message",
            "id": "msg_test",
            "role": "assistant",
            "status": "completed",
            "content": [{"type": "output_text", "text": text, "annotations": []}],
        }

    @staticmethod
    def _call(arguments="{}", call_id="call_test", name="read_filter"):
        return {
            "type": "function_call",
            "id": "fc_test",
            "status": "completed",
            "name": name,
            "arguments": arguments,
            "call_id": call_id,
        }

    @staticmethod
    def _response(output, status="completed"):
        return {
            "id": "resp_test",
            "object": "response",
            "created_at": 0,
            "model": "test-model",
            "status": status,
            "error": None,
            "output": output,
        }

    def _client(self, responses):
        queued = deque(responses)

        def handle(request):
            self.requests.append(json.loads(request.content))
            response = queued.popleft()
            if isinstance(response, Exception):
                raise response
            if isinstance(response, httpx.Response):
                return response
            return httpx.Response(200, json=response)

        sdk = OpenAI(
            api_key="test-key",
            base_url="https://api.example.test/v1",
            max_retries=0,
            http_client=httpx.Client(transport=httpx.MockTransport(handle)),
        )
        self.addCleanup(sdk.close)
        loader = Mock()
        loader.load.return_value = "Test instructions."
        return ModelClient("test-model", sdk, prompt_loader=loader)

    def test_sends_prompt_history_tools_and_request_policy(self):
        client = self._client([self._response([self._message()])])
        history = self.history + [ConversationMessage(ConversationRole.AGENT, "Hello")]
        reply = client.respond(history)
        request = self.requests[0]
        self.assertEqual(reply.text, "What districts?")
        self.assertEqual(reply.calls, [])
        self.assertEqual(request["instructions"], "Test instructions.")
        self.assertEqual(request["tools"], TOOLS)
        self.assertEqual(request["model"], "test-model")
        self.assertFalse(request["store"])
        self.assertFalse(request["parallel_tool_calls"])
        self.assertEqual(request["max_output_tokens"], 4096)
        self.assertEqual(
            request["input"],
            [
                {"role": "user", "content": "Find a flat."},
                {"role": "assistant", "content": "Hello"},
            ],
        )

    def test_preserves_reasoning_and_function_items_for_continuation(self):
        reasoning = {
            "id": "rs_test",
            "type": "reasoning",
            "summary": [],
            "encrypted_content": "opaque",
        }
        client = self._client(
            [
                self._response(
                    [reasoning, self._call('{"price":{"max":1000}}', name="save_filter")]
                ),
                self._response([self._message("Saved.")]),
            ]
        )
        reply = client.respond(self.history)
        self.assertEqual(reply.calls[0].arguments, {"price": {"max": 1000}})
        context = reply.output + [
            {
                "type": "function_call_output",
                "call_id": reply.calls[0].call_id,
                "output": '{"ok":true}',
            }
        ]
        final = client.respond(self.history, context)
        self.assertEqual(final.text, "Saved.")
        self.assertEqual(self.requests[1]["input"][1:], context)
        self.assertEqual(self.requests[1]["instructions"], "Test instructions.")

    def test_returns_refusal_as_text(self):
        message = self._message()
        message["content"] = [{"type": "refusal", "refusal": "I cannot help with that."}]
        reply = self._client([self._response([message])]).respond(self.history)
        self.assertEqual(reply.text, "I cannot help with that.")

    def test_rejects_invalid_or_incomplete_responses(self):
        wrong_role = self._message()
        wrong_role["role"] = "user"
        incomplete_call = self._call()
        incomplete_call["status"] = "incomplete"
        unsupported_content = self._message()
        unsupported_content["content"] = [{"type": "unknown"}]
        invalid_text = self._message()
        invalid_text["content"][0]["text"] = None
        invalid_calls = [self._call(arguments=value) for value in ("bad json", "[]", "null", "1")]
        invalid_calls += [self._call(call_id=""), self._call(name="")]
        cases = [self._response([], status) for status in ("incomplete", "failed", "in_progress")]
        cases += [
            self._response([]),
            self._response(None),
            self._response([self._message(" \n")]),
            self._response([{"id": "rs_test", "type": "reasoning", "summary": []}]),
            self._response([self._call(), self._call()]),
            self._response([wrong_role]),
            self._response([incomplete_call]),
            self._response([unsupported_content]),
            self._response([invalid_text]),
            self._response([{"type": "unknown"}]),
        ]
        cases += [self._response([call]) for call in invalid_calls]
        for response in cases:
            with self.subTest(response=response):
                with self.assertRaises(ModelClientError):
                    self._client([response]).respond(self.history)

    def test_api_errors_and_timeouts_are_safe_to_display(self):
        failures = [
            httpx.Response(code, json={"error": {"message": "private details", "type": "test"}})
            for code in (401, 429, 500)
        ]
        failures.append(httpx.ReadTimeout("private details"))
        for failure in failures:
            with self.subTest(failure=failure):
                client = self._client([failure])
                with self.assertRaisesRegex(ModelClientError, "OpenAI request failed") as error:
                    client.respond(self.history)
                self.assertNotIn("private details", str(error.exception))

    def test_requires_valid_model_and_token_limit(self):
        for model in (None, "", "  ", 1):
            with self.subTest(model=model), self.assertRaises(ValueError):
                ModelClient(model, Mock())
        for tokens in (None, True, False, 0, -1, 1.5, "100"):
            with self.subTest(tokens=tokens), self.assertRaises(ValueError):
                ModelClient("test-model", Mock(), max_output_tokens=tokens)

    def test_empty_or_invalid_history_is_rejected_before_api_call(self):
        client = self._client([])
        with self.assertRaises(ValueError):
            client.respond([])
        message = ConversationMessage(ConversationRole.USER, "Hello")
        message.content = ""
        with self.assertRaises(ValueError):
            client.respond([message])
        self.assertEqual(self.requests, [])
