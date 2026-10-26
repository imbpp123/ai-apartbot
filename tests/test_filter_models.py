import unittest

from apartbot.domain.filter_models import ApartmentFilter, BerlinDistrict, IntRange, RentalPeriod


class IntRangeTests(unittest.TestCase):
    def test_accepts_one_or_two_integer_bounds(self):
        cases = (
            {"min": 1},
            {"max": 4},
            {"min": 2, "max": 5},
            {"min": 3, "max": 3},
            {"min": 0, "max": 0},
            {"min": -2, "max": -1},
        )
        for bounds in cases:
            with self.subTest(bounds=bounds):
                IntRange(**bounds).validate()

    def test_rejects_missing_bounds(self):
        with self.assertRaisesRegex(ValueError, "at least one bound"):
            IntRange()

    def test_rejects_reversed_bounds(self):
        with self.assertRaisesRegex(ValueError, "min must not exceed max"):
            IntRange(min=5, max=2)

    def test_rejects_non_integer_bounds(self):
        for name in ("min", "max"):
            for value in (True, False, 1.5, 1.0, "2", "", [], {}):
                with self.subTest(name=name, value=value):
                    with self.assertRaisesRegex(TypeError, f"{name} must be an integer"):
                        IntRange(**{name: value})

    def test_accepts_valid_edits(self):
        bounds = IntRange(min=1, max=3)
        bounds.min = 2
        bounds.max = 4
        bounds.validate()
        bounds.min = None
        bounds.validate()
        bounds.min = 4
        bounds.max = None
        bounds.validate()

    def test_rejects_invalid_bounds_after_edits(self):
        cases = (
            (None, None, ValueError),
            (5, 2, ValueError),
            (True, 2, TypeError),
            (1, False, TypeError),
            ("1", 2, TypeError),
            (1, 2.5, TypeError),
        )
        for minimum, maximum, error in cases:
            with self.subTest(minimum=minimum, maximum=maximum):
                bounds = IntRange(min=1, max=2)
                bounds.min = minimum
                bounds.max = maximum
                with self.assertRaises(error):
                    bounds.validate()


class ApartmentFilterTests(unittest.TestCase):
    def test_accepts_empty_filter(self):
        ApartmentFilter().validate()

    def test_accepts_partially_filled_filters(self):
        cases = (
            {"rental_period": RentalPeriod.LONG},
            {"rental_period": RentalPeriod.SHORT},
            {"rooms": IntRange(min=1)},
            {"rooms": IntRange(max=4)},
            {"rooms": IntRange(min=2, max=2)},
            {"price": IntRange(min=0)},
            {"price": IntRange(max=0)},
            {"price": IntRange(min=720, max=1500)},
            {"space": IntRange(min=1)},
            {"space": IntRange(max=80)},
            {"space": IntRange(min=40, max=60)},
            {"location": {BerlinDistrict.MITTE}},
            {"location": {BerlinDistrict.PANKOW, BerlinDistrict.NEUKOELLN}},
        )
        for fields in cases:
            with self.subTest(fields=fields):
                ApartmentFilter(**fields).validate()

    def test_accepts_complete_filter_with_all_districts(self):
        ApartmentFilter(
            rental_period=RentalPeriod.LONG,
            rooms=IntRange(min=1, max=3),
            price=IntRange(min=720, max=1500),
            location=set(BerlinDistrict),
            space=IntRange(min=40, max=80),
        ).validate()

    def test_requires_rental_period_enum(self):
        for value in ("long", "short", "any", "weekly", "", True, False, 0, {}):
            with self.subTest(value=value):
                with self.assertRaises(TypeError):
                    ApartmentFilter(rental_period=value)

    def test_requires_range_objects(self):
        for name in ("rooms", "price", "space"):
            for value in (True, False, 0, 2, 1.5, "", "any", {"min": 1}, [], ()):
                with self.subTest(name=name, value=value):
                    with self.assertRaisesRegex(TypeError, f"{name} must be an IntRange"):
                        ApartmentFilter(**{name: value})

    def test_rejects_zero_and_negative_rooms_and_space(self):
        for name in ("rooms", "space"):
            for bounds in ({"min": 0}, {"max": 0}, {"min": -1}, {"max": -1}):
                with self.subTest(name=name, bounds=bounds):
                    with self.assertRaisesRegex(ValueError, f"{name} bounds must be at least 1"):
                        ApartmentFilter(**{name: IntRange(**bounds)})

    def test_rejects_negative_price(self):
        for bounds in ({"min": -1}, {"max": -1}):
            with self.subTest(bounds=bounds):
                with self.assertRaisesRegex(ValueError, "price bounds must be at least 0"):
                    ApartmentFilter(price=IntRange(**bounds))

    def test_requires_district_set(self):
        for value in ([], (), frozenset({BerlinDistrict.MITTE}), "Mitte", "any", {}, 0, False):
            with self.subTest(value=value):
                with self.assertRaisesRegex(TypeError, "location must be a set"):
                    ApartmentFilter(location=value)

    def test_rejects_empty_district_set(self):
        with self.assertRaisesRegex(ValueError, "at least one district"):
            ApartmentFilter(location=set())

    def test_requires_district_enum_values(self):
        cases = (
            {"Mitte"},
            {"Unknown"},
            {"mitte"},
            {None},
            {1},
            {RentalPeriod.LONG},
            {BerlinDistrict.NEUKOELLN, "Mitte"},
        )
        for districts in cases:
            with self.subTest(districts=districts):
                with self.assertRaisesRegex(TypeError, "only BerlinDistrict values"):
                    ApartmentFilter(location=districts)

    def test_accepts_valid_edits(self):
        rooms = IntRange(min=1, max=3)
        districts = {BerlinDistrict.MITTE}
        apartment_filter = ApartmentFilter(rooms=rooms, location=districts)
        rooms.min = 2
        rooms.max = 4
        districts.add(BerlinDistrict.PANKOW)
        apartment_filter.rental_period = RentalPeriod.SHORT
        apartment_filter.price = IntRange(max=1000)
        apartment_filter.space = IntRange(min=40)
        apartment_filter.validate()

    def test_accepts_clearing_fields(self):
        apartment_filter = ApartmentFilter(
            rental_period=RentalPeriod.SHORT,
            rooms=IntRange(min=1),
            price=IntRange(max=1000),
            location={BerlinDistrict.MITTE},
            space=IntRange(min=40),
        )
        for name in ("rental_period", "rooms", "price", "location", "space"):
            setattr(apartment_filter, name, None)
            apartment_filter.validate()

    def test_rejects_wrong_field_types_after_edits(self):
        for name in ("rental_period", "rooms", "price", "location", "space"):
            with self.subTest(name=name):
                apartment_filter = ApartmentFilter()
                setattr(apartment_filter, name, "any")
                with self.assertRaises(TypeError):
                    apartment_filter.validate()

    def test_rejects_invalid_nested_ranges_at_construction_and_after_edits(self):
        cases = (
            (None, None, ValueError),
            (5, 2, ValueError),
            (True, 2, TypeError),
            (1, 1.5, TypeError),
            (-1, None, ValueError),
        )
        for name in ("rooms", "price", "space"):
            for minimum, maximum, error in cases:
                with self.subTest(name=name, minimum=minimum, maximum=maximum):
                    bounds = IntRange(min=1, max=2)
                    apartment_filter = ApartmentFilter(**{name: bounds})
                    bounds.min = minimum
                    bounds.max = maximum
                    with self.assertRaises(error):
                        apartment_filter.validate()
                    with self.assertRaises(error):
                        ApartmentFilter(**{name: bounds})

    def test_rejects_invalid_district_set_edits(self):
        districts = {BerlinDistrict.MITTE}
        apartment_filter = ApartmentFilter(location=districts)
        districts.add("Unknown")
        with self.assertRaisesRegex(TypeError, "only BerlinDistrict values"):
            apartment_filter.validate()
        districts.clear()
        with self.assertRaisesRegex(ValueError, "at least one district"):
            apartment_filter.validate()
