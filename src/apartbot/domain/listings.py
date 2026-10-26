"""Normalized source messages and listings."""

from dataclasses import dataclass
from decimal import Decimal, InvalidOperation

from apartbot.domain.filters import DISTRICTS


@dataclass(frozen=True, slots=True)
class Listing:
    rental_term: str | None = None
    rooms: Decimal | None = None
    warm_rent_cents: int | None = None
    cold_rent_cents: int | None = None
    area_m2: Decimal | None = None
    district: str | None = None
    is_exchange: bool | None = None


@dataclass(frozen=True, slots=True)
class SourceMessage:
    source: str
    message_id: str
    text: str
    url: str | None
    listing: Listing

    @classmethod
    def from_dict(cls, raw: object) -> "SourceMessage":
        if not isinstance(raw, dict):
            raise ValueError("Source message must be an object.")
        required = {"source", "message_id", "text", "listing"}
        if not required.issubset(raw) or set(raw) - required - {"url"}:
            raise ValueError("Source message has invalid fields.")
        for name in ("source", "message_id"):
            if not isinstance(raw[name], str) or not raw[name].strip():
                raise ValueError(f"{name}: a non-empty string is required.")
        if not isinstance(raw["text"], str):
            raise ValueError("text: a string is required.")
        url = raw.get("url")
        if url is not None and not isinstance(url, str):
            raise ValueError("url: a string or null is required.")
        fields = raw["listing"]
        listing_fields = {
            "rental_term",
            "rooms",
            "warm_rent_cents",
            "cold_rent_cents",
            "area_m2",
            "district",
            "is_exchange",
        }
        if not isinstance(fields, dict) or set(fields) != listing_fields:
            raise ValueError("listing: invalid fields.")
        rental_term = fields["rental_term"]
        if rental_term is not None and (
            not isinstance(rental_term, str) or rental_term not in ("short_term", "long_term")
        ):
            raise ValueError("rental_term: invalid rental term.")
        district = fields["district"]
        if district is not None and (not isinstance(district, str) or district not in DISTRICTS):
            raise ValueError("district: unsupported district.")
        is_exchange = fields["is_exchange"]
        if is_exchange is not None and type(is_exchange) is not bool:
            raise ValueError("is_exchange: a boolean or null is required.")
        listing = Listing(
            rental_term=rental_term,
            rooms=cls._parse_decimal("rooms", fields["rooms"]),
            warm_rent_cents=cls._parse_cents("warm_rent_cents", fields["warm_rent_cents"]),
            cold_rent_cents=cls._parse_cents("cold_rent_cents", fields["cold_rent_cents"]),
            area_m2=cls._parse_decimal("area_m2", fields["area_m2"]),
            district=district,
            is_exchange=is_exchange,
        )
        return cls(raw["source"], raw["message_id"], raw["text"], url, listing)

    @staticmethod
    def _parse_decimal(name: str, value: object) -> Decimal | None:
        if value is None:
            return None
        if type(value) not in (int, float, Decimal):
            raise ValueError(f"{name}: a number or null is required.")
        try:
            result = Decimal(str(value))
        except InvalidOperation as error:
            raise ValueError(f"{name}: invalid number.") from error
        if not result.is_finite() or result <= 0:
            raise ValueError(f"{name}: a positive finite number is required.")
        return result

    @staticmethod
    def _parse_cents(name: str, value: object) -> int | None:
        if value is not None and (type(value) is not int or value < 0):
            raise ValueError(f"{name}: non-negative integer cents or null are required.")
        return value
