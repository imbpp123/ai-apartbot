import json
import unittest
from dataclasses import replace
from decimal import Decimal

from apartbot.domain.filters import (
    DISTRICTS,
    FIELDS,
    ActiveFilter,
    FilterState,
    FilterUpdate,
    FilterValue,
    NumericRange,
    PriceRange,
    SearchFilter,
)
from apartbot.domain.listings import Listing, SourceMessage
from apartbot.domain.matching import ListingMatcher, MatchResult
from apartbot.domain.validation import FilterValidator


class FilterTests(unittest.TestCase):
    def setUp(self):
        self.validator = FilterValidator()

    @staticmethod
    def ready_filter():
        return SearchFilter(**{name: FilterValue("any") for name in FIELDS})

    def test_new_filter_has_six_unknown_fields(self):
        draft = SearchFilter()
        self.validator.validate(draft)
        self.assertEqual(self.validator.missing_fields(draft), FIELDS)
        self.assertEqual(FilterState().draft, draft)
        self.assertIsNone(FilterState().active)
        with self.assertRaises(ValueError):
            self.validator.validate_ready(draft)

    def test_all_any_is_ready(self):
        self.validator.validate_ready(self.ready_filter())
        self.assertEqual(self.validator.missing_fields(self.ready_filter()), ())

    def test_state_requires_correct_value_presence(self):
        for state, value in (
            ("missing", None),
            ("unknown", "long_term"),
            ("any", "long_term"),
            ("value", None),
        ):
            with self.subTest(state=state, value=value), self.assertRaises(ValueError):
                self.validator.validate(SearchFilter(rental_term=FilterValue(state, value)))

    def test_mutable_values_cannot_act_as_enum_strings(self):
        class MutableEnum:
            def __init__(self, value):
                self.value = value

            def __eq__(self, other):
                return self.value == other

        for draft in (
            SearchFilter(rental_term=FilterValue(MutableEnum("any"))),
            SearchFilter(
                price=FilterValue("value", PriceRange(max_cents=100, kind=MutableEnum("warm")))
            ),
        ):
            with self.subTest(draft=draft), self.assertRaises(ValueError):
                self.validator.validate(draft)

    def test_nested_mutable_values_are_not_valid_domain_values(self):
        for name, value in (
            ("districts", (["Mitte"],)),
            ("districts", ["Mitte"]),
            ("rooms", NumericRange(min=[Decimal("2")])),
            ("price", PriceRange(max_cents=[100], kind="warm")),
            ("price", PriceRange(max_cents=100, kind=["warm"])),
        ):
            with self.subTest(name=name, value=value), self.assertRaises(ValueError):
                self.validator.validate(SearchFilter(**{name: FilterValue("value", value)}))

    def test_enum_values_and_types_are_checked(self):
        for name, value in (
            ("rental_term", "forever"),
            ("rental_term", 1),
            ("exchange", "include"),
            ("exchange", True),
            ("rooms", PriceRange(max_cents=100)),
            ("price", NumericRange(min=Decimal("1"))),
        ):
            with self.subTest(name=name, value=value), self.assertRaises(ValueError):
                self.validator.validate(SearchFilter(**{name: FilterValue("value", value)}))

    def test_decimal_ranges_accept_fractional_equal_and_one_sided_bounds(self):
        for value in (
            NumericRange(min=Decimal("2.5")),
            NumericRange(max=Decimal("60.25")),
            NumericRange(Decimal("2.5"), Decimal("2.5")),
        ):
            for name in ("rooms", "area"):
                with self.subTest(name=name, value=value):
                    self.validator.validate(SearchFilter(**{name: FilterValue("value", value)}))

    def test_decimal_ranges_reject_empty_reversed_non_positive_and_invalid_types(self):
        invalid_ranges = [NumericRange(), NumericRange(Decimal("3"), Decimal("2"))]
        for bound in (
            Decimal("0"),
            Decimal("-0.1"),
            Decimal("NaN"),
            Decimal("sNaN"),
            Decimal("Infinity"),
            Decimal("-Infinity"),
            True,
            2,
            2.5,
            "2.5",
        ):
            invalid_ranges.extend((NumericRange(min=bound), NumericRange(max=bound)))
        for name in ("rooms", "area"):
            for value in invalid_ranges:
                with self.subTest(name=name, value=value), self.assertRaises(ValueError):
                    self.validator.validate(SearchFilter(**{name: FilterValue("value", value)}))

    def test_price_without_kind_keeps_budget_but_is_not_ready(self):
        draft = replace(
            self.ready_filter(), price=FilterValue("value", PriceRange(max_cents=150000))
        )
        self.validator.validate(draft)
        self.assertEqual(self.validator.missing_fields(draft), ("price.kind",))
        self.assertEqual(draft.price.value.max_cents, 150000)
        with self.assertRaises(ValueError):
            self.validator.validate_ready(draft)

    def test_price_accepts_zero_equal_and_one_sided_integer_bounds(self):
        for value in (
            PriceRange(min_cents=0, kind="warm"),
            PriceRange(max_cents=0, kind="cold"),
            PriceRange(150000, 150000, "warm"),
        ):
            with self.subTest(value=value):
                self.validator.validate_ready(
                    replace(self.ready_filter(), price=FilterValue("value", value))
                )

    def test_price_rejects_empty_reversed_negative_fractional_and_bool_bounds(self):
        values = [PriceRange(kind="warm"), PriceRange(101, 100, "warm"), PriceRange(0, 1, "Warm")]
        for bound in (-1, 1.5, Decimal("1"), True, "100"):
            values.extend((PriceRange(min_cents=bound), PriceRange(max_cents=bound)))
        for value in values:
            with self.subTest(value=value), self.assertRaises(ValueError):
                self.validator.validate(SearchFilter(price=FilterValue("value", value)))

    def test_districts_require_a_non_empty_tuple_of_supported_values(self):
        self.validator.validate(SearchFilter(districts=FilterValue("value", DISTRICTS)))
        for value in ((), ["Mitte"], ("Wedding",), (None,), "Mitte"):
            with self.subTest(value=value), self.assertRaises(ValueError):
                self.validator.validate(SearchFilter(districts=FilterValue("value", value)))

    def test_updates_preserve_other_fields_and_can_remove_a_constraint(self):
        original = SearchFilter(
            rental_term=FilterValue("value", "long_term"),
            rooms=FilterValue("value", NumericRange(min=Decimal("2.5"))),
        )
        updated = self.validator.apply_updates(original, [FilterUpdate("rooms", "any")])
        self.assertEqual(updated.rooms, FilterValue("any"))
        self.assertEqual(updated.rental_term, original.rental_term)
        self.assertEqual(original.rooms.state, "value")
        self.assertEqual(self.validator.apply_updates(original, []), original)

    def test_updates_are_atomic_and_reject_duplicates_and_unknown_fields(self):
        original = self.ready_filter()
        for updates in (
            [
                FilterUpdate("rooms", "value", NumericRange(min=Decimal("2"))),
                FilterUpdate("price", "value", PriceRange(max_cents=-1)),
            ],
            [FilterUpdate("rooms", "any"), FilterUpdate("rooms", "unknown")],
            [FilterUpdate("balcony", "any")],
            [None],
        ):
            with self.subTest(updates=updates), self.assertRaises(ValueError):
                self.validator.apply_updates(original, updates)
            self.assertEqual(original, self.ready_filter())

    def test_updates_reject_invalid_collections_and_accept_an_iterator(self):
        original = self.ready_filter()
        for updates in (None, "", b"", {}, {"rooms": "any"}, 1):
            with self.subTest(updates=updates), self.assertRaises(ValueError):
                self.validator.apply_updates(original, updates)
        result = self.validator.apply_updates(original, iter([FilterUpdate("rooms", "unknown")]))
        self.assertEqual(result.rooms, FilterValue())

    def test_validation_checks_the_whole_result(self):
        invalid = SearchFilter(price=FilterValue("value", PriceRange(max_cents=-1)))
        with self.assertRaises(ValueError):
            self.validator.apply_updates(invalid, [FilterUpdate("rooms", "any")])
        repaired = self.validator.apply_updates(invalid, [FilterUpdate("price", "any")])
        self.assertEqual(repaired.price, FilterValue("any"))

    def test_models_and_nested_values_can_be_updated(self):
        draft = SearchFilter(districts=FilterValue("value", ("Mitte",)))
        for model, attribute, value in (
            (draft, "districts", FilterValue("any")),
            (draft.districts, "state", "any"),
            (NumericRange(min=Decimal("1")), "min", Decimal("2")),
            (PriceRange(max_cents=1), "max_cents", 2),
            (FilterUpdate("rooms", "unknown"), "state", "any"),
            (ActiveFilter(draft, 1), "version", 2),
            (FilterState(draft), "draft", SearchFilter()),
        ):
            with self.subTest(model=model):
                setattr(model, attribute, value)
                self.assertEqual(getattr(model, attribute), value)

    def test_serialized_filter_is_json_safe_and_does_not_expose_collections(self):
        draft = SearchFilter(
            rooms=FilterValue("value", NumericRange(min=Decimal("2.50"))),
            price=FilterValue("value", PriceRange(max_cents=150000, kind="warm")),
            districts=FilterValue("value", ("Mitte",)),
        )
        result = draft.to_dict()
        self.assertEqual(result["rooms"]["value"], {"min": "2.50", "max": None})
        self.assertEqual(result["price"]["value"]["max_cents"], 150000)
        json.dumps(result)
        result["districts"]["value"].append("Pankow")
        self.assertEqual(draft.districts.value, ("Mitte",))


class SourceMessageTests(unittest.TestCase):
    @staticmethod
    def raw_message():
        return {
            "source": "mock",
            "message_id": "demo-001",
            "text": "Apartment",
            "url": None,
            "listing": {
                "rental_term": "long_term",
                "rooms": 2.5,
                "warm_rent_cents": 140000,
                "cold_rent_cents": 120000,
                "area_m2": 60.25,
                "district": "Mitte",
                "is_exchange": False,
            },
        }

    def test_parses_numbers_without_binary_float_comparison(self):
        message = SourceMessage.from_dict(self.raw_message())
        self.assertEqual(message.listing.rooms, Decimal("2.5"))
        self.assertEqual(message.listing.area_m2, Decimal("60.25"))
        self.assertEqual(message.source, "mock")
        self.assertFalse(message.listing.is_exchange)

    def test_optional_url_and_explicit_unknown_listing_fields(self):
        raw = self.raw_message()
        raw.pop("url")
        raw["listing"] = dict.fromkeys(raw["listing"])
        message = SourceMessage.from_dict(raw)
        self.assertIsNone(message.url)
        self.assertEqual(message.listing, Listing())

    def test_requires_identity_text_and_listing_structure(self):
        invalid = [None, [], {}, {**self.raw_message(), "extra": True}]
        for name in ("source", "message_id"):
            for value in (None, "", " ", 1, True):
                invalid.append({**self.raw_message(), name: value})
        for name, value in (("text", None), ("url", 42), ("listing", []), ("listing", {})):
            invalid.append({**self.raw_message(), name: value})
        for raw in invalid:
            with self.subTest(raw=raw), self.assertRaises(ValueError):
                SourceMessage.from_dict(raw)

    def test_rejects_wrong_listing_enums_and_boolean_types(self):
        for name, value in (
            ("rental_term", "forever"),
            ("rental_term", 1),
            ("district", "Wedding"),
            ("district", 1),
            ("is_exchange", 0),
            ("is_exchange", "false"),
        ):
            raw = self.raw_message()
            raw["listing"][name] = value
            with self.subTest(name=name, value=value), self.assertRaises(ValueError):
                SourceMessage.from_dict(raw)

    def test_rejects_non_positive_non_finite_and_non_numeric_decimal_fields(self):
        for name in ("rooms", "area_m2"):
            for value in (0, -1, float("inf"), float("nan"), Decimal("sNaN"), True, "2.5", [], {}):
                raw = self.raw_message()
                raw["listing"][name] = value
                with self.subTest(name=name, value=value), self.assertRaises(ValueError):
                    SourceMessage.from_dict(raw)

    def test_cents_are_non_negative_integers_without_bool_coercion(self):
        for name in ("warm_rent_cents", "cold_rent_cents"):
            for value in (-1, 1.5, True, "100", Decimal("100")):
                raw = self.raw_message()
                raw["listing"][name] = value
                with self.subTest(name=name, value=value), self.assertRaises(ValueError):
                    SourceMessage.from_dict(raw)
            raw = self.raw_message()
            raw["listing"][name] = 0
            self.assertEqual(getattr(SourceMessage.from_dict(raw).listing, name), 0)

    def test_does_not_retain_mutable_source_objects(self):
        raw = self.raw_message()
        message = SourceMessage.from_dict(raw)
        raw["listing"]["district"] = "Pankow"
        self.assertEqual(message.listing.district, "Mitte")
        message.listing.rooms = Decimal("3")
        message.text = "Updated apartment"
        self.assertEqual(raw["listing"]["rooms"], 2.5)
        self.assertEqual(raw["text"], "Apartment")


class ListingMatcherTests(unittest.TestCase):
    def setUp(self):
        self.matcher = ListingMatcher()
        self.filter = SearchFilter(
            rental_term=FilterValue("value", "long_term"),
            rooms=FilterValue("value", NumericRange(Decimal("2"), Decimal("3"))),
            price=FilterValue("value", PriceRange(0, 150000, "warm")),
            area=FilterValue("value", NumericRange(Decimal("50"), Decimal("65.5"))),
            districts=FilterValue("value", ("Mitte", "Pankow")),
            exchange=FilterValue("value", "exclude"),
        )
        self.listing = Listing(
            "long_term", Decimal("2.5"), 140000, 120000, Decimal("60"), "Mitte", False
        )

    def test_all_constraints_and_inclusive_fractional_boundaries(self):
        for listing in (
            self.listing,
            replace(self.listing, rooms=Decimal("2"), warm_rent_cents=0, area_m2=Decimal("50")),
            replace(
                self.listing,
                rooms=Decimal("3"),
                warm_rent_cents=150000,
                area_m2=Decimal("65.5"),
                district="Pankow",
            ),
        ):
            with self.subTest(listing=listing):
                self.assertEqual(self.matcher.match(listing, self.filter).decision, "match")

    def test_result_can_be_updated_without_affecting_new_matches(self):
        result = self.matcher.match(self.listing, self.filter)
        result.decision = "no_match"
        result.reasons = ("Changed result",)
        self.assertEqual(self.matcher.match(self.listing, self.filter), MatchResult("match"))

    def test_each_constraint_is_required(self):
        for changes in (
            {"rental_term": "short_term"},
            {"rooms": Decimal("1.999")},
            {"rooms": Decimal("3.001")},
            {"warm_rent_cents": 150001},
            {"area_m2": Decimal("49.999")},
            {"area_m2": Decimal("65.501")},
            {"district": "Friedrichshain-Kreuzberg"},
            {"is_exchange": True},
        ):
            with self.subTest(changes=changes):
                result = self.matcher.match(replace(self.listing, **changes), self.filter)
                self.assertEqual(result.decision, "no_match")
                self.assertTrue(result.reasons)

    def test_unknown_required_property_never_matches(self):
        for name in (
            "rental_term",
            "rooms",
            "warm_rent_cents",
            "area_m2",
            "district",
            "is_exchange",
        ):
            with self.subTest(name=name):
                result = self.matcher.match(replace(self.listing, **{name: None}), self.filter)
                self.assertEqual(result.decision, "unknown_fields")
                self.assertIn(name, result.reasons[0])

    def test_known_failure_overrides_unknown_fields(self):
        result = self.matcher.match(
            replace(self.listing, rooms=None, is_exchange=True), self.filter
        )
        self.assertEqual(result.decision, "no_match")
        self.assertTrue(any("rooms" in reason for reason in result.reasons))
        self.assertTrue(any("exchange" in reason for reason in result.reasons))

    def test_all_any_matches_unknown_listing(self):
        result = self.matcher.match(Listing(), FilterTests.ready_filter())
        self.assertEqual(result.decision, "match")
        self.assertEqual(result.reasons, ())

    def test_warm_and_cold_are_not_substituted(self):
        self.assertEqual(
            self.matcher.match(replace(self.listing, warm_rent_cents=None), self.filter).decision,
            "unknown_fields",
        )
        cold_filter = replace(
            self.filter, price=FilterValue("value", PriceRange(max_cents=130000, kind="cold"))
        )
        self.assertEqual(self.matcher.match(self.listing, cold_filter).decision, "match")
        self.assertEqual(
            self.matcher.match(replace(self.listing, cold_rent_cents=None), cold_filter).decision,
            "unknown_fields",
        )
        self.assertEqual(
            self.matcher.match(replace(self.listing, cold_rent_cents=130001), cold_filter).decision,
            "no_match",
        )

    def test_one_sided_ranges_and_exchange_only(self):
        filter = replace(
            self.filter,
            rooms=FilterValue("value", NumericRange(max=Decimal("2.5"))),
            area=FilterValue("value", NumericRange(min=Decimal("60"))),
            price=FilterValue("value", PriceRange(min_cents=140000, kind="warm")),
            exchange=FilterValue("value", "only"),
        )
        self.assertEqual(
            self.matcher.match(replace(self.listing, is_exchange=True), filter).decision, "match"
        )
        self.assertEqual(self.matcher.match(self.listing, filter).decision, "no_match")

    def test_match_requires_a_ready_valid_filter(self):
        with self.assertRaises(ValueError):
            self.matcher.match(self.listing, SearchFilter())
        with self.assertRaises(ValueError):
            self.matcher.match(
                self.listing,
                replace(self.filter, price=FilterValue("value", PriceRange(max_cents=150000))),
            )


if __name__ == "__main__":
    unittest.main()
