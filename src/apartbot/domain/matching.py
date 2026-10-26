"""Deterministic matching against a confirmed filter."""

from dataclasses import dataclass

from apartbot.domain.filters import FIELDS, SearchFilter
from apartbot.domain.listings import Listing
from apartbot.domain.validation import FilterValidator


@dataclass(frozen=True, slots=True)
class MatchResult:
    decision: str
    reasons: tuple[str, ...] = ()


class ListingMatcher:
    def match(self, listing: Listing, filter: SearchFilter) -> MatchResult:
        FilterValidator().validate_ready(filter)
        failures: list[str] = []
        unknown: list[str] = []
        for name in FIELDS:
            item = getattr(filter, name)
            if item.state == "any":
                continue
            property_name = name
            if name == "price":
                property_name = f"{item.value.kind}_rent_cents"
            elif name == "area":
                property_name = "area_m2"
            elif name == "districts":
                property_name = "district"
            elif name == "exchange":
                property_name = "is_exchange"
            actual = getattr(listing, property_name)
            if actual is None:
                unknown.append(f"{property_name}: unknown.")
                continue
            expected = item.value
            if name in ("rooms", "area"):
                valid = self._in_range(actual, expected.min, expected.max)
            elif name == "price":
                valid = self._in_range(actual, expected.min_cents, expected.max_cents)
            elif name == "districts":
                valid = actual in expected
            elif name == "exchange":
                valid = actual is (expected == "only")
            else:
                valid = actual == expected
            if not valid:
                failures.append(f"{name}: does not match.")
        if failures:
            return MatchResult("no_match", tuple(failures + unknown))
        if unknown:
            return MatchResult("unknown_fields", tuple(unknown))
        return MatchResult("match")

    @staticmethod
    def _in_range(actual, minimum, maximum) -> bool:
        return (minimum is None or actual >= minimum) and (maximum is None or actual <= maximum)
