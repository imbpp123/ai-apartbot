"""Immutable search filter values."""

from dataclasses import dataclass, field
from decimal import Decimal
from typing import TypeAlias

FIELDS = ("rental_term", "rooms", "price", "area", "districts", "exchange")
DISTRICTS = ("Mitte", "Pankow", "Friedrichshain-Kreuzberg")


@dataclass(frozen=True, slots=True)
class NumericRange:
    min: Decimal | None = None
    max: Decimal | None = None


@dataclass(frozen=True, slots=True)
class PriceRange:
    min_cents: int | None = None
    max_cents: int | None = None
    kind: str | None = None


FilterData: TypeAlias = str | NumericRange | PriceRange | tuple[str, ...] | None


@dataclass(frozen=True, slots=True)
class FilterValue:
    state: str = "unknown"
    value: FilterData = None


@dataclass(frozen=True, slots=True)
class SearchFilter:
    rental_term: FilterValue = field(default_factory=FilterValue)
    rooms: FilterValue = field(default_factory=FilterValue)
    price: FilterValue = field(default_factory=FilterValue)
    area: FilterValue = field(default_factory=FilterValue)
    districts: FilterValue = field(default_factory=FilterValue)
    exchange: FilterValue = field(default_factory=FilterValue)

    def to_dict(self) -> dict[str, dict[str, object]]:
        result: dict[str, dict[str, object]] = {}
        for name in FIELDS:
            item = getattr(self, name)
            result[name] = {
                "state": item.state,
                "value": self._serialize_value(item.value),
            }
        return result

    @staticmethod
    def _serialize_value(value: FilterData) -> object:
        if isinstance(value, NumericRange):
            return {
                "min": str(value.min) if value.min is not None else None,
                "max": str(value.max) if value.max is not None else None,
            }
        if isinstance(value, PriceRange):
            return {
                "min_cents": value.min_cents,
                "max_cents": value.max_cents,
                "kind": value.kind,
            }
        if isinstance(value, tuple):
            return list(value)
        return value


@dataclass(frozen=True, slots=True)
class FilterUpdate:
    field: str
    state: str
    value: FilterData = None


@dataclass(frozen=True, slots=True)
class ActiveFilter:
    filter: SearchFilter
    version: int


@dataclass(frozen=True, slots=True)
class FilterState:
    draft: SearchFilter = field(default_factory=SearchFilter)
    active: ActiveFilter | None = None
