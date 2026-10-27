import unittest
from unittest.mock import patch

from apartbot.domain.filter_models import ApartmentFilter, BerlinDistrict, IntRange, RentalPeriod
from apartbot.repository.filter_repository import FilterRepository
from apartbot.service.filter_service import FilterService


class FilterServiceTests(unittest.TestCase):
    def setUp(self):
        self.repository = FilterRepository()
        self.service = FilterService(self.repository)

    @staticmethod
    def _make_filter():
        return ApartmentFilter(
            rental_period=RentalPeriod.LONG,
            rooms=IntRange(min=1, max=3),
            price=IntRange(min=720, max=1500),
            location={BerlinDistrict.MITTE, BerlinDistrict.PANKOW},
            space=IntRange(min=40, max=80),
        )

    def test_partial_update_preserves_other_fields(self):
        self.repository.save_editable(self._make_filter())
        updated = self.service.update_filter(price=IntRange(max=1200))
        expected = self._make_filter()
        expected.price = IntRange(max=1200)
        self.assertEqual(updated, expected)
        self.assertEqual(self.service.read_editable(), expected)
        self.assertIsNone(self.service.read_active())

    def test_updates_all_fields_together(self):
        expected = self._make_filter()
        updated = self.service.update_filter(
            rental_period=expected.rental_period,
            rooms=expected.rooms,
            price=expected.price,
            location=expected.location,
            space=expected.space,
        )
        self.assertEqual(updated, expected)
        self.assertEqual(self.service.read_editable(), expected)

    def test_none_removes_each_condition(self):
        for name in ("rental_period", "rooms", "price", "location", "space"):
            with self.subTest(name=name):
                self.repository.save_editable(self._make_filter())
                updated = self.service.update_filter(**{name: None})
                expected = self._make_filter()
                setattr(expected, name, None)
                self.assertEqual(updated, expected)
                self.assertEqual(self.service.read_editable(), expected)

    def test_update_inputs_and_result_do_not_change_saved_data(self):
        rooms = IntRange(min=1)
        price = IntRange(max=1000)
        districts = {BerlinDistrict.MITTE}
        updated = self.service.update_filter(rooms=rooms, price=price, location=districts)
        rooms.min = 2
        price.max = 2000
        districts.add(BerlinDistrict.NEUKOELLN)
        updated.rental_period = RentalPeriod.SHORT
        self.assertEqual(
            self.service.read_editable(),
            ApartmentFilter(
                rooms=IntRange(min=1), price=IntRange(max=1000), location={BerlinDistrict.MITTE}
            ),
        )

    def test_invalid_updates_keep_saved_filters_and_preparation(self):
        self.repository.save_editable(self._make_filter())
        previous_active = ApartmentFilter(price=IntRange(max=500))
        self.repository.save_active(previous_active)
        self.service.prepare_activation()
        invalid_range = IntRange(min=1, max=3)
        invalid_range.min = 4
        cases = (
            ({"unknown": None}, TypeError),
            ({"rental_period": "long"}, TypeError),
            ({"location": {"Mitte", "Pankow"}}, TypeError),
            ({"price": "any"}, TypeError),
            ({"location": set()}, ValueError),
            ({"rooms": invalid_range}, ValueError),
            ({"price": IntRange(max=-1)}, ValueError),
            ({"rental_period": RentalPeriod.SHORT, "rooms": False}, TypeError),
        )
        for changes, error in cases:
            with self.subTest(changes=changes):
                with self.assertRaises(error):
                    self.service.update_filter(**changes)
                self.assertEqual(self.service.read_editable(), self._make_filter())
                self.assertEqual(self.service.read_active(), previous_active)
        self.assertEqual(self.service.activate_filter(), self._make_filter())

    def test_failed_save_keeps_data_and_preparation(self):
        self.repository.save_editable(self._make_filter())
        self.service.prepare_activation()
        with patch.object(
            self.repository, "save_editable", side_effect=RuntimeError("write failed")
        ):
            with self.assertRaisesRegex(RuntimeError, "write failed"):
                self.service.update_filter(price=IntRange(max=1000))
        self.assertEqual(self.service.read_editable(), self._make_filter())
        self.assertIsNone(self.service.read_active())
        self.assertEqual(self.service.activate_filter(), self._make_filter())

    def test_full_summary_uses_saved_values(self):
        self.repository.save_editable(self._make_filter())
        self.assertEqual(
            self.service.prepare_activation(),
            "Rental period: long-term\n"
            "Rooms: from 1 to 3\n"
            "Price (€/month): from 720 to 1500\n"
            "Location (Bezirk): Mitte, Pankow\n"
            "Area (m²): from 40 to 80",
        )

    def test_empty_summary_shows_all_fields_and_all_messages(self):
        self.assertEqual(
            self.service.prepare_activation(),
            "Rental period: no restrictions\n"
            "Rooms: no restrictions\n"
            "Price (€/month): no restrictions\n"
            "Location (Bezirk): all of Berlin\n"
            "Area (m²): no restrictions\n"
            "You will receive all incoming messages.",
        )

    def test_range_summaries(self):
        labels = {"rooms": "Rooms", "price": "Price (€/month)", "space": "Area (m²)"}
        cases = (
            (None, "no restrictions"),
            (IntRange(min=2), "from 2"),
            (IntRange(max=4), "up to 4"),
            (IntRange(min=2, max=2), "2"),
            (IntRange(min=2, max=4), "from 2 to 4"),
        )
        for name, label in labels.items():
            for bounds, expected in cases:
                with self.subTest(name=name, bounds=bounds):
                    self.service.update_filter(**{name: bounds})
                    self.assertIn(
                        f"{label}: {expected}", self.service.prepare_activation().splitlines()
                    )

    def test_zero_price_is_shown_as_a_condition(self):
        self.service.update_filter(price=IntRange(min=0, max=0))
        summary = self.service.prepare_activation()
        self.assertIn("Price (€/month): 0", summary.splitlines())
        self.assertNotIn("You will receive all incoming messages.", summary)

    def test_rental_period_summaries(self):
        cases = (
            (None, "no restrictions"),
            (RentalPeriod.LONG, "long-term"),
            (RentalPeriod.SHORT, "short-term"),
        )
        for period, expected in cases:
            with self.subTest(period=period):
                self.service.update_filter(rental_period=period)
                self.assertIn(
                    f"Rental period: {expected}", self.service.prepare_activation().splitlines()
                )

    def test_district_summary_is_sorted_and_keeps_umlauts(self):
        self.service.update_filter(
            location={BerlinDistrict.PANKOW, BerlinDistrict.NEUKOELLN, BerlinDistrict.MITTE}
        )
        self.assertIn(
            "Location (Bezirk): Mitte, Neukölln, Pankow",
            self.service.prepare_activation().splitlines(),
        )

    def test_preparation_validates_repository_data(self):
        invalid_filter = self._make_filter()
        invalid_filter.location.clear()
        with patch.object(self.repository, "read_editable", return_value=invalid_filter):
            with self.assertRaises(ValueError):
                self.service.prepare_activation()
        self.assertIsNone(self.service.read_active())
        with self.assertRaises(RuntimeError):
            self.service.activate_filter()

    def test_previous_active_filter_stays_until_activation(self):
        previous = ApartmentFilter(price=IntRange(max=500))
        self.repository.save_active(previous)
        updated = self.service.update_filter(price=IntRange(max=1000))
        self.service.prepare_activation()
        self.assertEqual(self.service.read_active(), previous)
        self.assertEqual(self.service.activate_filter(), updated)
        self.assertEqual(self.service.read_active(), updated)
        self.assertEqual(self.service.read_editable(), updated)

    def test_empty_filter_can_be_activated(self):
        self.service.prepare_activation()
        self.assertEqual(self.service.activate_filter(), ApartmentFilter())
        self.assertEqual(self.service.read_active(), ApartmentFilter())

    def test_activation_requires_preparation(self):
        with self.assertRaisesRegex(RuntimeError, "Prepare a filter summary"):
            self.service.activate_filter()
        self.assertIsNone(self.service.read_active())

    def test_activation_consumes_preparation(self):
        self.service.prepare_activation()
        self.service.activate_filter()
        with self.assertRaises(RuntimeError):
            self.service.activate_filter()
        self.assertEqual(self.service.read_active(), ApartmentFilter())

    def test_changed_conditions_require_new_summary(self):
        self.repository.save_editable(self._make_filter())
        self.service.prepare_activation()
        updated = self.service.update_filter(price=IntRange(max=1000))
        with self.assertRaises(RuntimeError):
            self.service.activate_filter()
        self.assertIsNone(self.service.read_active())
        self.service.prepare_activation()
        self.assertEqual(self.service.activate_filter(), updated)

    def test_restoring_previous_conditions_still_requires_new_summary(self):
        self.service.prepare_activation()
        self.service.update_filter(rooms=IntRange(min=1))
        self.service.update_filter(rooms=None)
        with self.assertRaises(RuntimeError):
            self.service.activate_filter()
        self.assertIsNone(self.service.read_active())

    def test_unchanged_updates_keep_preparation(self):
        self.repository.save_editable(self._make_filter())
        self.service.prepare_activation()
        self.service.update_filter()
        self.service.update_filter(
            price=IntRange(min=720, max=1500),
            location={BerlinDistrict.PANKOW, BerlinDistrict.MITTE},
        )
        self.assertEqual(self.service.activate_filter(), self._make_filter())

    def test_activation_detects_changes_saved_outside_service(self):
        self.repository.save_editable(self._make_filter())
        previous_active = ApartmentFilter()
        self.repository.save_active(previous_active)
        self.service.prepare_activation()
        self.repository.save_editable(ApartmentFilter(price=IntRange(max=1000)))
        with self.assertRaisesRegex(RuntimeError, "Filter changed"):
            self.service.activate_filter()
        self.assertEqual(self.service.read_active(), previous_active)
        self.repository.save_editable(self._make_filter())
        with self.assertRaises(RuntimeError):
            self.service.activate_filter()

    def test_failed_activation_keeps_active_filter_and_preparation(self):
        previous = ApartmentFilter(price=IntRange(max=500))
        self.repository.save_active(previous)
        self.repository.save_editable(self._make_filter())
        self.service.prepare_activation()
        with patch.object(self.repository, "save_active", side_effect=RuntimeError("write failed")):
            with self.assertRaisesRegex(RuntimeError, "write failed"):
                self.service.activate_filter()
        self.assertEqual(self.service.read_active(), previous)
        self.assertEqual(self.service.activate_filter(), self._make_filter())

    def test_detached_read_edits_do_not_change_prepared_snapshot(self):
        self.repository.save_editable(self._make_filter())
        self.service.prepare_activation()
        detached = self.service.read_editable()
        detached.price.max = 2000
        detached.location.clear()
        self.assertEqual(self.service.activate_filter(), self._make_filter())

    def test_activation_result_does_not_change_saved_filters(self):
        self.repository.save_editable(self._make_filter())
        self.service.prepare_activation()
        activated = self.service.activate_filter()
        activated.rooms.min = 2
        activated.location.clear()
        self.assertEqual(self.service.read_active(), self._make_filter())
        self.assertEqual(self.service.read_editable(), self._make_filter())

    def test_preparation_belongs_to_service_instance(self):
        other = FilterService(self.repository)
        self.service.prepare_activation()
        with self.assertRaises(RuntimeError):
            other.activate_filter()
        self.assertEqual(self.service.activate_filter(), ApartmentFilter())
