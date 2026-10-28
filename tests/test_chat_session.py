import json
import unittest
from collections import deque
from copy import deepcopy
from unittest.mock import patch

from apartbot.adapters.model_client import ModelClientError, ModelReply, ToolCall
from apartbot.domain.conversation_models import ConversationRole
from apartbot.domain.filter_models import ApartmentFilter, IntRange
from apartbot.repository.conversation_repository import ConversationRepository
from apartbot.repository.filter_repository import FilterRepository
from apartbot.service.chat_session import ChatSession
from apartbot.service.filter_service import FilterService
from apartbot.service.permission_guard import PermissionGuard
from apartbot.service.tool_orchestration import ToolOrchestration


class FakeConsole:
    def __init__(self, inputs):
        self.inputs = iter(inputs)
        self.output = []
        self.prompts = []

    def read(self, prompt):
        self.prompts.append(prompt)
        value = next(self.inputs, EOFError())
        if isinstance(value, BaseException):
            raise value
        return value

    def write(self, text):
        self.output.append(text)


class FakeModel:
    def __init__(self, replies):
        self.replies = deque(replies)
        self.requests = []

    def respond(self, history, context):
        self.requests.append((deepcopy(history), deepcopy(context)))
        reply = self.replies.popleft()
        if isinstance(reply, BaseException):
            raise reply
        return reply


class ChatSessionTests(unittest.TestCase):
    def setUp(self):
        self.filters = FilterRepository()
        self.service = FilterService(self.filters)
        self.tools = ToolOrchestration(self.service, PermissionGuard())
        self.conversation = ConversationRepository()

    @staticmethod
    def _call(name, arguments=None, call_id="call_1"):
        arguments = arguments if arguments is not None else {}
        return ModelReply(
            "",
            [ToolCall(call_id, name, arguments)],
            [
                {
                    "type": "function_call",
                    "call_id": call_id,
                    "name": name,
                    "arguments": json.dumps(arguments),
                }
            ],
        )

    @staticmethod
    def _text(text="Please confirm the filter."):
        return ModelReply(text, [], [])

    def _run(self, inputs, replies, max_rounds=8):
        ui = FakeConsole(inputs)
        model = FakeModel(replies)
        ChatSession(model, self.tools, self.conversation, ui, max_rounds=max_rounds).run()
        return ui, model

    def test_full_flow_edits_displays_and_activates_after_yes(self):
        ui, model = self._run(
            ["Set price to 1000 and finish.", "yes", "/exit"],
            [
                self._call("read_filter"),
                self._call("save_filter", {"price": {"max": 1000}}, "call_2"),
                self._call("prepare_activation", call_id="call_3"),
                self._text(),
            ],
        )
        self.assertEqual(self.service.read_active(), ApartmentFilter(price=IntRange(max=1000)))
        summary = next(text for text in ui.output if text.startswith("Rental period:"))
        self.assertEqual(len(summary.splitlines()), 5)
        self.assertIn("Price (€/month): up to 1000", summary)
        self.assertIn("Activate this filter?", ui.prompts[1])
        self.assertIn("Filter activated.", ui.output)
        self.assertEqual(len(model.requests), 4)
        context = model.requests[-1][1]
        self.assertEqual(context[-1]["type"], "function_call_output")
        self.assertEqual(json.loads(context[-1]["output"])["result"]["summary"], summary)
        self.assertEqual(self.conversation.read()[-2].role, ConversationRole.USER)
        self.assertEqual(self.conversation.read()[-2].content, "yes")

    def test_refusal_keeps_previous_active_filter(self):
        previous = ApartmentFilter(price=IntRange(max=800))
        self.filters.save_active(previous)
        ui, _ = self._run(
            ["Finish.", "no", "/exit"], [self._call("prepare_activation"), self._text()]
        )
        self.assertEqual(self.service.read_active(), previous)
        self.assertIn("Filter was not activated. You can change its conditions.", ui.output)

    def test_failed_activation_keeps_previous_filter_and_reports_error(self):
        previous = ApartmentFilter(price=IntRange(max=800))
        self.filters.save_active(previous)
        with patch.object(self.filters, "save_active", side_effect=RuntimeError("write failed")):
            ui, _ = self._run(
                ["Finish.", "yes", "/exit"], [self._call("prepare_activation"), self._text()]
            )
        self.assertEqual(self.service.read_active(), previous)
        self.assertIn("Activation failed: write failed", ui.output)
        self.assertFalse(self.tools.confirmation_pending)

    def test_filter_changed_during_confirmation_input_cannot_activate(self):
        ui = FakeConsole(["Finish.", "yes", "/exit"])
        model = FakeModel(
            [
                self._call("prepare_activation"),
                self._text(),
                self._text("Review changed conditions."),
            ]
        )
        original_read = ui.read

        def read_with_change(prompt):
            value = original_read(prompt)
            if value == "yes":
                self.service.update_filter(price=IntRange(max=900))
            return value

        with patch.object(ui, "read", side_effect=read_with_change):
            ChatSession(model, self.tools, self.conversation, ui).run()
        self.assertIsNone(self.service.read_active())
        self.assertEqual(len(model.requests), 3)
        self.assertNotIn("Filter activated.", ui.output)

    def test_confirmation_with_changes_requires_new_summary(self):
        ui, model = self._run(
            ["Finish.", "yes, but price 900", "yes", "/exit"],
            [
                self._call("prepare_activation"),
                self._text(),
                self._call("save_filter", {"price": {"max": 900}}, "call_2"),
                self._call("prepare_activation", call_id="call_3"),
                self._text(),
            ],
        )
        summaries = [text for text in ui.output if text.startswith("Rental period:")]
        self.assertEqual(len(summaries), 2)
        self.assertIn("Price (€/month): up to 900", summaries[-1])
        self.assertEqual(ui.output.count("Filter activated."), 1)
        self.assertEqual(self.service.read_active(), ApartmentFilter(price=IntRange(max=900)))
        self.assertEqual(model.requests[2][0][-1].content, "yes, but price 900")

    def test_empty_filter_requires_and_accepts_confirmation(self):
        ui, _ = self._run(
            ["Finish.", "YES", "/exit"], [self._call("prepare_activation"), self._text()]
        )
        self.assertEqual(self.service.read_active(), ApartmentFilter())
        self.assertTrue(any("all incoming messages" in text for text in ui.output))

    def test_model_cannot_activate_before_user_confirmation(self):
        ui, model = self._run(
            ["Finish.", "no", "/exit"],
            [
                self._call("prepare_activation"),
                self._call("activate_filter", call_id="call_2"),
                self._text(),
            ],
        )
        result = json.loads(model.requests[-1][1][-1]["output"])
        self.assertEqual(result["error"]["code"], "permission_denied")
        self.assertIsNone(self.service.read_active())
        self.assertNotIn("Filter activated.", ui.output)

    def test_yes_without_summary_is_an_ordinary_message(self):
        _, model = self._run(["yes", "/exit"], [self._text("Describe your filter.")])
        self.assertEqual(len(model.requests), 1)
        self.assertIsNone(self.service.read_active())

    def test_model_cannot_replace_or_repeat_the_prepared_summary(self):
        ui, _ = self._run(
            ["Finish.", "no", "/exit"],
            [
                self._call("prepare_activation"),
                self._text("Rewritten summary with different values."),
            ],
        )
        self.assertNotIn("Rewritten summary with different values.", ui.output)
        self.assertEqual(sum(text.startswith("Rental period:") for text in ui.output), 1)

    def test_questions_after_summary_still_receive_model_answers(self):
        ui, _ = self._run(
            ["Finish.", "What is monthly rent?", "no", "/exit"],
            [
                self._call("prepare_activation"),
                self._text(),
                self._text("Rent paid each month."),
            ],
        )
        self.assertIn("Rent paid each month.", ui.output)

    def test_edits_after_summary_allow_model_to_explain_changed_conditions(self):
        ui, _ = self._run(
            ["Finish and revise.", "/exit"],
            [
                self._call("prepare_activation"),
                self._call("save_filter", {"price": {"max": 900}}, "call_2"),
                self._text("Conditions changed. Please review them again."),
            ],
        )
        self.assertIn("Conditions changed. Please review them again.", ui.output)
        self.assertFalse(self.tools.confirmation_pending)

    def test_api_error_keeps_saved_changes_and_allows_next_message(self):
        ui, model = self._run(
            ["Set price 1000.", "Continue.", "/exit"],
            [
                self._call("save_filter", {"price": {"max": 1000}}),
                ModelClientError("OpenAI request failed."),
                self._text("What districts?"),
            ],
        )
        self.assertEqual(self.service.read_editable().price, IntRange(max=1000))
        self.assertIn("OpenAI request failed.", ui.output)
        self.assertEqual(model.requests[-1][1], [])
        self.assertEqual(
            [message.content for message in self.conversation.read()],
            [
                "Set price 1000.",
                "Continue.",
                "What districts?",
            ],
        )

    def test_round_limit_stops_model_loop(self):
        ui, model = self._run(
            ["Read filter.", "/exit"],
            [
                self._call("read_filter"),
                self._call("read_filter", call_id="call_2"),
            ],
            max_rounds=2,
        )
        self.assertEqual(len(model.requests), 2)
        self.assertIn("Model tool round limit reached. Please send another message.", ui.output)

    def test_tool_limit_stops_without_another_api_request(self):
        self.tools = ToolOrchestration(self.service, PermissionGuard(), max_calls=1)
        ui, model = self._run(
            ["Read filter.", "/exit"],
            [
                self._call("read_filter"),
                self._call("read_filter", call_id="call_2"),
            ],
        )
        self.assertEqual(len(model.requests), 2)
        self.assertIn("Tool call limit reached. Please send another message.", ui.output)

    def test_repeated_call_id_is_rejected_before_repeating_side_effects(self):
        ui, _ = self._run(
            ["Change price.", "/exit"],
            [
                self._call("save_filter", {"price": {"max": 1000}}),
                self._call("save_filter", {"price": {"max": 900}}),
            ],
        )
        self.assertEqual(self.service.read_editable().price, IntRange(max=1000))
        self.assertIn("OpenAI repeated a tool call identifier.", ui.output)

    def test_local_commands_and_empty_input_do_not_call_model(self):
        ui, model = self._run([" ", "/help", "/unknown", "/exit"], [])
        self.assertEqual(model.requests, [])
        self.assertEqual(self.conversation.read(), [])
        self.assertIn("Please enter a message.", ui.output)
        self.assertIn("Unknown command. Use /help or /exit.", ui.output)

    def test_eof_and_interrupt_exit_cleanly(self):
        for signal in (EOFError(), KeyboardInterrupt()):
            with self.subTest(signal=signal):
                ui, model = self._run([signal], [])
                self.assertEqual(ui.output[-1], "Goodbye.")
                self.assertEqual(model.requests, [])

    def test_requires_positive_round_limit(self):
        for limit in (None, True, False, 0, -1, 1.5):
            with self.subTest(limit=limit), self.assertRaises(ValueError):
                ChatSession(
                    FakeModel([]), self.tools, self.conversation, FakeConsole([]), max_rounds=limit
                )
