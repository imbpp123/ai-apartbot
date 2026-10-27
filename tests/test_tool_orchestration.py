import json
import unittest
from unittest.mock import patch

from apartbot.domain.filter_models import ApartmentFilter, BerlinDistrict, IntRange, RentalPeriod
from apartbot.repository.filter_repository import FilterRepository
from apartbot.service.filter_service import FilterService
from apartbot.service.permission_guard import PermissionGuard
from apartbot.service.tool_orchestration import ToolOrchestration


class ToolOrchestrationTests(unittest.TestCase):
    def setUp(self):
        self.repository = FilterRepository()
        self.service = FilterService(self.repository)
        self.guard = PermissionGuard()
        self.tools = ToolOrchestration(self.service, self.guard)

    @staticmethod
    def _make_filter():
        return ApartmentFilter(
            rental_period=RentalPeriod.LONG,
            rooms=IntRange(min=1, max=3),
            price=IntRange(min=720, max=1500),
            location={BerlinDistrict.MITTE, BerlinDistrict.PANKOW},
            space=IntRange(min=40, max=80),
        )

    def _assert_error(self, result, code):
        self.assertFalse(result["ok"])
        self.assertEqual(result["error"]["code"], code)
        json.dumps(result)

    def _prepare_and_approve(self):
        result = self.tools.execute("prepare_activation", {})
        self.assertTrue(result["ok"])
        summary = result["result"]["summary"]
        self.tools.record_summary_displayed(summary)
        self.tools.confirm_activation(True)
        return summary

    def test_read_distinguishes_missing_active_filter_from_empty_filter(self):
        result = self.tools.execute("read_filter", {})
        self.assertTrue(result["ok"])
        self.assertEqual(
            result["result"]["editable"],
            {"rental_period": None, "rooms": None, "price": None, "location": None, "space": None},
        )
        self.assertIsNone(result["result"]["active"])
        self.repository.save_active(ApartmentFilter())
        result = self.tools.execute("read_filter", {})
        self.assertEqual(result["result"]["active"], result["result"]["editable"])

    def test_save_converts_json_values_and_returns_json_data(self):
        result = self.tools.execute(
            "save_filter",
            {
                "rental_period": "long",
                "rooms": {"min": 1, "max": 3},
                "price": {"min": 720, "max": 1500},
                "location": ["Pankow", "Mitte", "Mitte"],
                "space": {"min": 40, "max": 80},
            },
        )
        self.assertTrue(result["ok"])
        self.assertEqual(self.service.read_editable(), self._make_filter())
        self.assertEqual(result["result"]["location"], ["Mitte", "Pankow"])
        self.assertEqual(result["result"]["rental_period"], "long")
        self.assertEqual(json.loads(json.dumps(result)), result)

    def test_save_is_partial_and_null_clears_conditions(self):
        self.repository.save_editable(self._make_filter())
        result = self.tools.execute("save_filter", {"price": {"max": 1000}, "location": None})
        self.assertTrue(result["ok"])
        expected = self._make_filter()
        expected.price = IntRange(max=1000)
        expected.location = None
        self.assertEqual(self.service.read_editable(), expected)
        self.assertEqual(result["result"]["price"], {"min": None, "max": 1000})
        changes = {name: None for name in ("rental_period", "rooms", "price", "location", "space")}
        self.assertTrue(self.tools.execute("save_filter", changes)["ok"])
        self.assertEqual(self.service.read_editable(), ApartmentFilter())

    def test_rejects_invalid_arguments_without_changing_filters(self):
        self.repository.save_editable(self._make_filter())
        previous_active = ApartmentFilter(price=IntRange(max=500))
        self.repository.save_active(previous_active)
        cases = (
            {"unknown": 1},
            {"approved": True},
            {1: None},
            {"rental_period": "weekly"},
            {"rental_period": "any"},
            {"rental_period": False},
            {"rooms": 2},
            {"rooms": {}},
            {"rooms": {"min": True}},
            {"rooms": {"min": 1.5}},
            {"rooms": {"min": "1"}},
            {"rooms": {"min": 3, "max": 1}},
            {"rooms": {"min": 0}},
            {"rooms": {"unknown": 2}},
            {"rooms": {1: 2}},
            {"price": "any"},
            {"price": {"max": -1}},
            {"space": {"max": 0}},
            {"location": "Mitte"},
            {"location": {"Mitte"}},
            {"location": []},
            {"location": [1]},
            {"location": ["Unknown"]},
            {"rental_period": "short", "price": {"min": False}},
        )
        for arguments in cases:
            with self.subTest(arguments=arguments):
                self.tools.begin_turn()
                self._assert_error(
                    self.tools.execute("save_filter", arguments), "invalid_arguments"
                )
                self.assertEqual(self.service.read_editable(), self._make_filter())
                self.assertEqual(self.service.read_active(), previous_active)

    def test_no_argument_tools_reject_extra_arguments(self):
        for name in ("read_filter", "prepare_activation", "activate_filter"):
            with self.subTest(name=name):
                self._assert_error(
                    self.tools.execute(name, {"approved": True}), "invalid_arguments"
                )
        self.assertIsNone(self.service.read_active())

    def test_unknown_tools_cannot_confirm_display_or_reset_budget(self):
        for name in ("confirm_activation", "record_summary_displayed", "begin_turn", "__class__"):
            with self.subTest(name=name):
                self._assert_error(self.tools.execute(name, {}), "unknown_tool")
        self.assertIsNone(self.service.read_active())

    def test_requires_object_arguments_and_string_tool_name(self):
        for name, arguments in ((None, {}), ([], {}), ("read_filter", None), ("read_filter", "{}")):
            with self.subTest(name=name, arguments=arguments):
                self._assert_error(self.tools.execute(name, arguments), "invalid_arguments")

    def test_preparation_alone_cannot_activate_or_confirm(self):
        self.assertTrue(self.tools.execute("prepare_activation", {})["ok"])
        with self.assertRaises(PermissionError):
            self.tools.confirm_activation(True)
        self._assert_error(self.tools.execute("activate_filter", {}), "permission_denied")
        self.assertIsNone(self.service.read_active())

    def test_display_without_confirmation_cannot_activate(self):
        result = self.tools.execute("prepare_activation", {})
        self.tools.record_summary_displayed(result["result"]["summary"])
        self._assert_error(self.tools.execute("activate_filter", {}), "permission_denied")

    def test_missing_summary_cannot_be_confirmed_or_activated(self):
        with self.assertRaises(PermissionError):
            self.tools.confirm_activation(True)
        self._assert_error(self.tools.execute("activate_filter", {}), "permission_denied")

    def test_user_permission_activates_once(self):
        self.repository.save_editable(self._make_filter())
        self._prepare_and_approve()
        result = self.tools.execute("activate_filter", {})
        self.assertTrue(result["ok"])
        self.assertEqual(self.service.read_active(), self._make_filter())
        self.assertEqual(json.loads(json.dumps(result)), result)
        self._assert_error(self.tools.execute("activate_filter", {}), "permission_denied")

    def test_empty_filter_also_requires_and_accepts_user_permission(self):
        self._assert_error(self.tools.execute("activate_filter", {}), "permission_denied")
        summary = self._prepare_and_approve()
        self.assertIn("You will receive all incoming messages.", summary)
        self.assertTrue(self.tools.execute("activate_filter", {})["ok"])
        self.assertEqual(self.service.read_active(), ApartmentFilter())

    def test_refusal_requires_new_summary_and_permission(self):
        result = self.tools.execute("prepare_activation", {})
        self.tools.record_summary_displayed(result["result"]["summary"])
        self.tools.confirm_activation(False)
        with self.assertRaises(PermissionError):
            self.tools.confirm_activation(True)
        self._assert_error(self.tools.execute("activate_filter", {}), "permission_denied")
        self.assertIsNone(self.service.read_active())

    def test_display_must_match_the_exact_current_summary(self):
        for summary in ("Different summary", "Rental period: no restrictions", None):
            with self.subTest(summary=summary):
                self.tools.begin_turn()
                self._prepare_and_approve()
                with self.assertRaises(PermissionError):
                    self.tools.record_summary_displayed(summary)
                self._assert_error(self.tools.execute("activate_filter", {}), "permission_denied")

    def test_changing_conditions_revokes_permission(self):
        previous = ApartmentFilter(price=IntRange(max=500))
        self.repository.save_active(previous)
        self._prepare_and_approve()
        self.assertTrue(self.tools.execute("save_filter", {"rooms": {"min": 1}})["ok"])
        self._assert_error(self.tools.execute("activate_filter", {}), "permission_denied")
        self.assertEqual(self.service.read_active(), previous)
        self._prepare_and_approve()
        self.assertTrue(self.tools.execute("activate_filter", {})["ok"])

    def test_reverting_conditions_does_not_restore_permission(self):
        self._prepare_and_approve()
        self.tools.execute("save_filter", {"rooms": {"min": 1}})
        self.tools.execute("save_filter", {"rooms": None})
        self._assert_error(self.tools.execute("activate_filter", {}), "permission_denied")

    def test_unchanged_save_preserves_permission(self):
        self.repository.save_editable(self._make_filter())
        self._prepare_and_approve()
        self.assertTrue(
            self.tools.execute("save_filter", {"price": {"min": 720, "max": 1500}})["ok"]
        )
        self.assertTrue(self.tools.execute("activate_filter", {})["ok"])

    def test_invalid_save_preserves_permission_for_unchanged_filter(self):
        self._prepare_and_approve()
        self._assert_error(
            self.tools.execute("save_filter", {"rooms": {"min": False}}), "invalid_arguments"
        )
        self.assertTrue(self.tools.execute("activate_filter", {})["ok"])

    def test_new_preparation_revokes_previous_permission(self):
        self._prepare_and_approve()
        self.assertTrue(self.tools.execute("prepare_activation", {})["ok"])
        self._assert_error(self.tools.execute("activate_filter", {}), "permission_denied")

    def test_service_changes_and_reverts_are_detected_by_revision(self):
        self._prepare_and_approve()
        self.service.update_filter(rooms=IntRange(min=1))
        self.service.update_filter(rooms=None)
        self._assert_error(self.tools.execute("activate_filter", {}), "permission_denied")

    def test_preparation_outside_orchestration_requires_new_display(self):
        self._prepare_and_approve()
        self.service.prepare_activation()
        self._assert_error(self.tools.execute("activate_filter", {}), "permission_denied")

    def test_repository_changes_are_detected_before_confirmation(self):
        result = self.tools.execute("prepare_activation", {})
        self.repository.save_editable(self._make_filter())
        with self.assertRaises(PermissionError):
            self.tools.record_summary_displayed(result["result"]["summary"])

    def test_tool_results_cannot_change_the_pending_snapshot(self):
        self.repository.save_editable(self._make_filter())
        result = self.tools.execute("prepare_activation", {})
        summary = result["result"]["summary"]
        result["result"]["filter"]["price"]["max"] = 9999
        result["result"]["filter"]["location"].clear()
        self.tools.record_summary_displayed(summary)
        self.tools.confirm_activation(True)
        self.assertTrue(self.tools.execute("activate_filter", {})["ok"])
        self.assertEqual(self.service.read_active(), self._make_filter())

    def test_failed_activation_preserves_active_filter_and_consumes_permission(self):
        previous = ApartmentFilter(price=IntRange(max=500))
        self.repository.save_active(previous)
        self._prepare_and_approve()
        with patch.object(self.repository, "save_active", side_effect=RuntimeError("write failed")):
            self._assert_error(self.tools.execute("activate_filter", {}), "execution_error")
        self.assertEqual(self.service.read_active(), previous)
        self._assert_error(self.tools.execute("activate_filter", {}), "permission_denied")

    def test_execution_errors_are_returned_and_revoke_permission(self):
        for error in (RuntimeError("database unavailable"), OSError("private details")):
            with self.subTest(error=error):
                self.tools.begin_turn()
                self._prepare_and_approve()
                with patch.object(self.service, "read_active", side_effect=error):
                    result = self.tools.execute("read_filter", {})
                self._assert_error(result, "execution_error")
                if isinstance(error, OSError):
                    self.assertEqual(result["error"]["message"], "Tool execution failed")
                self._assert_error(self.tools.execute("activate_filter", {}), "permission_denied")

    def test_limit_counts_failed_calls_and_resets_only_from_application(self):
        tools = ToolOrchestration(self.service, self.guard, max_calls=2)
        self._assert_error(tools.execute("begin_turn", {}), "unknown_tool")
        self._assert_error(tools.execute("save_filter", {"price": False}), "invalid_arguments")
        self._assert_error(tools.execute("save_filter", {"price": {"max": 1000}}), "call_limit")
        self.assertEqual(self.service.read_editable(), ApartmentFilter())
        tools.begin_turn()
        self.assertTrue(tools.execute("read_filter", {})["ok"])

    def test_new_turn_does_not_grant_permission(self):
        self.tools.execute("prepare_activation", {})
        self.tools.begin_turn()
        self._assert_error(self.tools.execute("activate_filter", {}), "permission_denied")

    def test_permission_can_be_used_in_the_next_user_turn(self):
        self._prepare_and_approve()
        self.tools.begin_turn()
        self.assertTrue(self.tools.execute("activate_filter", {})["ok"])

    def test_call_limit_must_be_a_positive_integer(self):
        for max_calls in (None, True, False, 0, -1, 1.5, "6"):
            with self.subTest(max_calls=max_calls):
                with self.assertRaises(ValueError):
                    ToolOrchestration(self.service, self.guard, max_calls=max_calls)
