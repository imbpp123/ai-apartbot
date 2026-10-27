import unittest

from apartbot.domain.filter_models import ApartmentFilter, BerlinDistrict, IntRange
from apartbot.service.permission_guard import PermissionGuard


class PermissionGuardTests(unittest.TestCase):
    def setUp(self):
        self.guard = PermissionGuard()

    @staticmethod
    def _make_filter():
        return ApartmentFilter(price=IntRange(max=1000), location={BerlinDistrict.MITTE})

    def _approve(self):
        self.guard.record_displayed_filter(self._make_filter(), 1)
        self.guard.confirm(True)

    def test_activation_requires_permission(self):
        with self.assertRaises(PermissionError):
            self.guard.require_activation(self._make_filter(), 1)

    def test_confirmation_requires_displayed_summary(self):
        with self.assertRaises(PermissionError):
            self.guard.confirm(True)

    def test_displaying_summary_does_not_grant_permission(self):
        self.guard.record_displayed_filter(self._make_filter(), 1)
        with self.assertRaises(PermissionError):
            self.guard.require_activation(self._make_filter(), 1)

    def test_permission_is_used_once(self):
        self._approve()
        self.guard.require_activation(self._make_filter(), 1)
        with self.assertRaises(PermissionError):
            self.guard.require_activation(self._make_filter(), 1)

    def test_empty_filter_can_be_authorized(self):
        self.guard.record_displayed_filter(ApartmentFilter(), 0)
        self.guard.confirm(True)
        self.guard.require_activation(ApartmentFilter(), 0)

    def test_refusal_requires_a_new_display_before_confirmation(self):
        self._approve()
        self.guard.confirm(False)
        with self.assertRaises(PermissionError):
            self.guard.confirm(True)
        with self.assertRaises(PermissionError):
            self.guard.require_activation(self._make_filter(), 1)

    def test_displayed_filter_is_an_independent_snapshot(self):
        source = self._make_filter()
        self.guard.record_displayed_filter(source, 1)
        source.price.max = 2000
        source.location.clear()
        self.guard.confirm(True)
        self.guard.require_activation(self._make_filter(), 1)

    def test_changed_values_invalidate_permission(self):
        changed_price = self._make_filter()
        changed_price.price.max = 2000
        changed_location = self._make_filter()
        changed_location.location.add(BerlinDistrict.PANKOW)
        for changed in (changed_price, changed_location):
            with self.subTest(changed=changed):
                self._approve()
                with self.assertRaises(PermissionError):
                    self.guard.require_activation(changed, 1)
                with self.assertRaises(PermissionError):
                    self.guard.require_activation(self._make_filter(), 1)

    def test_changed_revision_invalidates_permission_even_with_same_values(self):
        self._approve()
        with self.assertRaises(PermissionError):
            self.guard.require_activation(self._make_filter(), 2)
        with self.assertRaises(PermissionError):
            self.guard.require_activation(self._make_filter(), 1)

    def test_new_display_requires_new_confirmation(self):
        self._approve()
        self.guard.record_displayed_filter(self._make_filter(), 1)
        with self.assertRaises(PermissionError):
            self.guard.require_activation(self._make_filter(), 1)
        self.guard.confirm(True)
        self.guard.require_activation(self._make_filter(), 1)

    def test_invalidate_removes_display_and_permission(self):
        self._approve()
        self.guard.invalidate()
        with self.assertRaises(PermissionError):
            self.guard.confirm(True)

    def test_invalid_response_cannot_preserve_previous_permission(self):
        for approved in (None, 0, 1, "yes", "false", [], {}):
            with self.subTest(approved=approved):
                self._approve()
                with self.assertRaises(TypeError):
                    self.guard.confirm(approved)
                with self.assertRaises(PermissionError):
                    self.guard.require_activation(self._make_filter(), 1)

    def test_invalid_display_cannot_preserve_previous_permission(self):
        invalid_filter = self._make_filter()
        invalid_filter.location.clear()
        cases = (
            (None, 1, TypeError),
            ({}, 1, TypeError),
            (invalid_filter, 1, ValueError),
            (self._make_filter(), -1, ValueError),
            (self._make_filter(), True, ValueError),
            (self._make_filter(), 1.0, ValueError),
        )
        for apartment_filter, revision, error in cases:
            with self.subTest(apartment_filter=apartment_filter, revision=revision):
                self._approve()
                with self.assertRaises(error):
                    self.guard.record_displayed_filter(apartment_filter, revision)
                with self.assertRaises(PermissionError):
                    self.guard.require_activation(self._make_filter(), 1)

    def test_invalid_activation_data_revokes_permission(self):
        invalid_filter = self._make_filter()
        invalid_filter.location = {"Mitte"}
        for apartment_filter, revision, error in (
            (None, 1, TypeError),
            (invalid_filter, 1, TypeError),
            (self._make_filter(), True, ValueError),
        ):
            with self.subTest(apartment_filter=apartment_filter, revision=revision):
                self._approve()
                with self.assertRaises(error):
                    self.guard.require_activation(apartment_filter, revision)
                with self.assertRaises(PermissionError):
                    self.guard.require_activation(self._make_filter(), 1)
