import json
import unittest

import httpx
from openai import OpenAI

from apartbot.domain.filter_models import ApartmentFilter, BerlinDistrict, IntRange
from apartbot.repository.filter_repository import FilterRepository
from apartbot.service.filter_service import FilterService
from apartbot.service.permission_guard import PermissionGuard
from apartbot.service.tool_definitions import TOOLS
from apartbot.service.tool_orchestration import ToolOrchestration


class ToolDefinitionsTests(unittest.TestCase):
    def setUp(self):
        self.repository = FilterRepository()
        self.service = FilterService(self.repository)
        self.tools = ToolOrchestration(self.service, PermissionGuard())

    def test_every_advertised_tool_can_be_executed(self):
        self.assertEqual(
            {tool["name"] for tool in TOOLS},
            {"read_filter", "save_filter", "prepare_activation", "activate_filter"},
        )
        arguments = {
            "read_filter": {},
            "save_filter": {"price": {"max": 1000}, "location": ["Neukölln"]},
            "prepare_activation": {},
            "activate_filter": {},
        }
        for tool in TOOLS:
            with self.subTest(name=tool["name"]):
                result = self.tools.execute(tool["name"], arguments[tool["name"]])
                self.assertTrue(result["ok"], result)
                if tool["name"] == "prepare_activation":
                    self.tools.record_summary_displayed(result["result"]["summary"])
                    self.tools.confirm_activation(True)
        self.assertEqual(
            self.service.read_active(),
            ApartmentFilter(price=IntRange(max=1000), location={BerlinDistrict.NEUKOELLN}),
        )

    def test_partial_update_schema_preserves_omission_and_null(self):
        tool = next(tool for tool in TOOLS if tool["name"] == "save_filter")
        self.assertFalse(tool["strict"])
        self.assertEqual(tool["parameters"]["required"], [])
        self.assertFalse(tool["parameters"]["additionalProperties"])
        self.assertEqual(
            set(tool["parameters"]["properties"]),
            {"rental_period", "rooms", "price", "location", "space"},
        )
        for schema in tool["parameters"]["properties"].values():
            self.assertIn("null", schema["type"])
        self.repository.save_editable(ApartmentFilter(rooms=IntRange(min=2)))
        self.assertTrue(self.tools.execute("save_filter", {"price": {"max": 1000}})["ok"])
        self.assertEqual(self.service.read_editable().rooms, IntRange(min=2))
        self.assertTrue(self.tools.execute("save_filter", {"rooms": None})["ok"])
        self.assertIsNone(self.service.read_editable().rooms)

    def test_no_argument_schemas_cannot_supply_confirmation(self):
        for tool in TOOLS:
            if tool["name"] == "save_filter":
                continue
            with self.subTest(name=tool["name"]):
                self.assertTrue(tool["strict"])
                self.assertEqual(tool["parameters"]["properties"], {})
                self.assertEqual(tool["parameters"]["required"], [])
                self.assertFalse(tool["parameters"]["additionalProperties"])
                result = self.tools.execute(tool["name"], {"approved": True})
                self.assertEqual(result["error"]["code"], "invalid_arguments")
        self.assertIsNone(self.service.read_active())

    def test_responses_sdk_sends_tools_and_its_function_call_can_be_executed(self):
        requests = []

        def handle_request(request):
            requests.append(json.loads(request.content))
            return httpx.Response(
                200,
                json={
                    "id": "resp_test",
                    "object": "response",
                    "created_at": 0,
                    "model": "test-model",
                    "output": [
                        {
                            "id": "fc_test",
                            "type": "function_call",
                            "call_id": "call_test",
                            "name": "save_filter",
                            "arguments": json.dumps({"price": {"max": 1200}}),
                            "status": "completed",
                        }
                    ],
                },
            )

        self.repository.save_editable(ApartmentFilter(rooms=IntRange(min=2)))
        with OpenAI(
            api_key="test-key",
            base_url="https://api.example.test/v1",
            http_client=httpx.Client(transport=httpx.MockTransport(handle_request)),
        ) as client:
            response = client.responses.create(
                model="test-model", input="Set rent up to 1200 euros.", tools=TOOLS, store=False
            )
        self.assertEqual(len(requests), 1)
        self.assertEqual(requests[0]["tools"], TOOLS)
        for tool in requests[0]["tools"]:
            self.assertEqual(tool["type"], "function")
            self.assertIn("name", tool)
            self.assertIn("description", tool)
            self.assertNotIn("function", tool)
        call = response.output[0]
        result = self.tools.execute(call.name, json.loads(call.arguments))
        self.assertTrue(result["ok"], result)
        self.assertEqual(
            self.service.read_editable(),
            ApartmentFilter(rooms=IntRange(min=2), price=IntRange(max=1200)),
        )
