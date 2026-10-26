import unittest

from apartbot.domain.filter_models import ApartmentFilter, BerlinDistrict, IntRange, RentalPeriod
from apartbot.repository.filter_repository import FilterRepository


class FilterRepositoryTests(unittest.TestCase):
    @staticmethod
    def _make_filter():
        return ApartmentFilter(
            rental_period=RentalPeriod.LONG,
            rooms=IntRange(min=1, max=3),
            price=IntRange(min=720, max=1500),
            location={BerlinDistrict.MITTE, BerlinDistrict.PANKOW},
            space=IntRange(min=40, max=80),
        )

    def test_starts_with_empty_editable_and_no_active_filter(self):
        repository = FilterRepository()
        self.assertEqual(repository.read_editable(), ApartmentFilter())
        self.assertIsNone(repository.read_active())

    def test_initial_editable_filter_requires_explicit_save(self):
        repository = FilterRepository()
        edited = repository.read_editable()
        edited.price = IntRange(max=1000)
        self.assertEqual(repository.read_editable(), ApartmentFilter())
        repository.save_editable(edited)
        self.assertEqual(repository.read_editable(), edited)
        self.assertIsNone(repository.read_active())

    def test_saves_independent_copies_of_input_filters(self):
        for state in ("editable", "active"):
            with self.subTest(state=state):
                repository = FilterRepository()
                source = self._make_filter()
                getattr(repository, f"save_{state}")(source)
                source.rental_period = RentalPeriod.SHORT
                source.rooms.min = 2
                source.price.max = 2000
                source.location.add(BerlinDistrict.NEUKOELLN)
                source.space.max = 100
                self.assertEqual(getattr(repository, f"read_{state}")(), self._make_filter())

    def test_reads_independent_copies_of_saved_filters(self):
        for state in ("editable", "active"):
            with self.subTest(state=state):
                repository = FilterRepository()
                getattr(repository, f"save_{state}")(self._make_filter())
                result = getattr(repository, f"read_{state}")()
                result.rental_period = RentalPeriod.SHORT
                result.rooms.max = 4
                result.price.min = 800
                result.location.clear()
                result.space.min = 50
                self.assertEqual(getattr(repository, f"read_{state}")(), self._make_filter())

    def test_saving_edits_keeps_previous_active_filter(self):
        repository = FilterRepository()
        repository.save_editable(self._make_filter())
        edited = repository.read_editable()
        repository.save_active(edited)
        edited.price.max = 2000
        edited.location.add(BerlinDistrict.NEUKOELLN)
        repository.save_editable(edited)
        self.assertEqual(repository.read_editable(), edited)
        self.assertEqual(repository.read_active(), self._make_filter())

    def test_saving_active_filter_keeps_editable_filter(self):
        repository = FilterRepository()
        source = self._make_filter()
        repository.save_editable(source)
        repository.save_active(source)
        active = repository.read_active()
        active.rooms.max = 4
        active.location.remove(BerlinDistrict.MITTE)
        repository.save_active(active)
        self.assertEqual(repository.read_active(), active)
        self.assertEqual(repository.read_editable(), self._make_filter())

    def test_can_replace_saved_filters_with_empty_filter(self):
        for state in ("editable", "active"):
            with self.subTest(state=state):
                repository = FilterRepository()
                save = getattr(repository, f"save_{state}")
                save(self._make_filter())
                save(ApartmentFilter())
                self.assertEqual(getattr(repository, f"read_{state}")(), ApartmentFilter())

    def test_repository_instances_have_independent_state(self):
        first = FilterRepository()
        second = FilterRepository()
        first.save_editable(self._make_filter())
        first.save_active(self._make_filter())
        self.assertEqual(second.read_editable(), ApartmentFilter())
        self.assertIsNone(second.read_active())
        second.save_editable(ApartmentFilter(price=IntRange(max=1000)))
        second.save_active(ApartmentFilter())
        self.assertEqual(first.read_editable(), self._make_filter())
        self.assertEqual(first.read_active(), self._make_filter())

    def test_rejects_wrong_input_types_without_changing_saved_filters(self):
        for state in ("editable", "active"):
            for value in (None, {}, "any", False, 0, IntRange(min=1)):
                with self.subTest(state=state, value=value):
                    repository = FilterRepository()
                    repository.save_editable(self._make_filter())
                    repository.save_active(self._make_filter())
                    with self.assertRaisesRegex(TypeError, "filter must be an ApartmentFilter"):
                        getattr(repository, f"save_{state}")(value)
                    self.assertEqual(repository.read_editable(), self._make_filter())
                    self.assertEqual(repository.read_active(), self._make_filter())

    def test_rejects_invalid_models_without_changing_saved_filters(self):
        invalid_range = self._make_filter()
        invalid_range.price.max = 100
        invalid_districts = self._make_filter()
        invalid_districts.location.add("Unknown")
        cases = ((invalid_range, ValueError), (invalid_districts, TypeError))
        for state in ("editable", "active"):
            for apartment_filter, error in cases:
                with self.subTest(state=state, error=error):
                    repository = FilterRepository()
                    repository.save_editable(self._make_filter())
                    repository.save_active(self._make_filter())
                    with self.assertRaises(error):
                        getattr(repository, f"save_{state}")(apartment_filter)
                    self.assertEqual(repository.read_editable(), self._make_filter())
                    self.assertEqual(repository.read_active(), self._make_filter())

    def test_failed_first_save_keeps_initial_state(self):
        invalid_filter = self._make_filter()
        invalid_filter.location.clear()
        for state in ("editable", "active"):
            with self.subTest(state=state):
                repository = FilterRepository()
                with self.assertRaises(ValueError):
                    getattr(repository, f"save_{state}")(invalid_filter)
                self.assertEqual(repository.read_editable(), ApartmentFilter())
                self.assertIsNone(repository.read_active())
