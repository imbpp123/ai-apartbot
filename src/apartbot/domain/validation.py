"""Search filter validation and atomic updates."""

from collections.abc import Iterable, Mapping
from dataclasses import replace
from decimal import Decimal

from apartbot.domain.filters import (
    DISTRICTS,
    FIELDS,
    FilterUpdate,
    FilterValue,
    NumericRange,
    PriceRange,
    SearchFilter,
)


class FilterValidator:
    def apply_updates(self, draft: SearchFilter, updates: Iterable[FilterUpdate]) -> SearchFilter:
        if not isinstance(draft, SearchFilter):
            raise ValueError("Invalid search filter.")
        if not isinstance(updates, Iterable) or isinstance(updates, (str, bytes, Mapping)):
            raise ValueError("Invalid filter updates.")
        changes: dict[str, FilterValue] = {}
        for update in updates:
            if not isinstance(update, FilterUpdate):
                raise ValueError("Invalid filter update.")
            if not isinstance(update.field, str) or update.field not in FIELDS:
                raise ValueError("Unknown filter field.")
            if update.field in changes:
                raise ValueError(f"Duplicate filter field: {update.field}.")
            changes[update.field] = FilterValue(update.state, update.value)
        result = replace(draft, **changes)
        self.validate(result)
        return result

    def validate(self, draft: SearchFilter) -> None:
        if not isinstance(draft, SearchFilter):
            raise ValueError("Invalid search filter.")
        for name in FIELDS:
            item = getattr(draft, name)
            if not isinstance(item, FilterValue):
                raise ValueError(f"{name}: invalid field value.")
            if not isinstance(item.state, str) or item.state not in ("unknown", "any", "value"):
                raise ValueError(f"{name}: invalid state.")
            if item.state != "value":
                if item.value is not None:
                    raise ValueError(f"{name}: {item.state} requires no value.")
                continue
            if item.value is None:
                raise ValueError(f"{name}: value is required.")
            self._validate_value(name, item.value)

    def missing_fields(self, draft: SearchFilter) -> tuple[str, ...]:
        self.validate(draft)
        missing = [name for name in FIELDS if getattr(draft, name).state == "unknown"]
        if draft.price.state == "value" and draft.price.value.kind is None:
            missing.append("price.kind")
        return tuple(missing)

    def validate_ready(self, draft: SearchFilter) -> None:
        missing = self.missing_fields(draft)
        if missing:
            raise ValueError("Filter is not ready: " + ", ".join(missing) + ".")

    def _validate_value(self, name: str, value: object) -> None:
        if name == "rental_term":
            if not isinstance(value, str) or value not in ("short_term", "long_term"):
                raise ValueError("rental_term: invalid rental term.")
        elif name in ("rooms", "area"):
            self._validate_numeric_range(name, value)
        elif name == "price":
            self._validate_price(value)
        elif name == "districts":
            if not isinstance(value, tuple) or not value:
                raise ValueError("districts: a non-empty tuple is required.")
            if any(
                not isinstance(district, str) or district not in DISTRICTS for district in value
            ):
                raise ValueError("districts: unsupported district.")
        elif name == "exchange":
            if not isinstance(value, str) or value not in ("exclude", "only"):
                raise ValueError("exchange: invalid exchange rule.")

    @staticmethod
    def _validate_numeric_range(name: str, value: object) -> None:
        if not isinstance(value, NumericRange):
            raise ValueError(f"{name}: a numeric range is required.")
        if value.min is None and value.max is None:
            raise ValueError(f"{name}: at least one bound is required.")
        for bound in (value.min, value.max):
            if bound is not None and (
                not isinstance(bound, Decimal) or not bound.is_finite() or bound <= 0
            ):
                raise ValueError(f"{name}: bounds must be positive finite decimals.")
        if value.min is not None and value.max is not None and value.min > value.max:
            raise ValueError(f"{name}: minimum exceeds maximum.")

    @staticmethod
    def _validate_price(value: object) -> None:
        if not isinstance(value, PriceRange):
            raise ValueError("price: a price range is required.")
        if value.min_cents is None and value.max_cents is None:
            raise ValueError("price: at least one bound is required.")
        for bound in (value.min_cents, value.max_cents):
            if bound is not None and (type(bound) is not int or bound < 0):
                raise ValueError("price: bounds must be non-negative integer cents.")
        if (
            value.min_cents is not None
            and value.max_cents is not None
            and value.min_cents > value.max_cents
        ):
            raise ValueError("price: minimum exceeds maximum.")
        if value.kind is not None and (
            not isinstance(value.kind, str) or value.kind not in ("warm", "cold")
        ):
            raise ValueError("price: invalid price kind.")
