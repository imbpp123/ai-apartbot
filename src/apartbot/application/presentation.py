from apartbot.domain.filters import FIELDS, FilterValue, NumericRange, PriceRange, SearchFilter
from apartbot.domain.listings import SourceMessage
from apartbot.domain.validation import FilterValidator


class SessionPresenter:
    LABELS = {
        "rental_term": "срок аренды",
        "rooms": "комнаты",
        "price": "цена EUR",
        "price.kind": "тип цены Warm/Kalt",
        "area": "площадь м²",
        "districts": "округа",
        "exchange": "обмен",
    }
    VALUES = {
        "long_term": "долгосрочно",
        "short_term": "краткосрочно",
        "warm": "Warm",
        "cold": "Kalt",
        "exclude": "исключён",
        "only": "только обмен",
    }
    HELP = (
        "bot> Apartbot: поиск по Берлину, EUR. Опишите квартиру.\n"
        "Поля: срок, комнаты, цена Warm/Kalt, площадь, округ, обмен.\n"
        "Округа: Mitte, Pankow, Friedrichshain-Kreuzberg.\n"
        "/help — справка; /filter — состояние; /confirm — подтвердить;\n"
        "/cancel — отменить изменения; /exit — выход.\n"
        "Источник: mock. Состояние хранится до выхода. Текст передаётся OpenAI.\n"
        "Лимиты: 4000 символов, 30 запросов, 30 секунд, 1500 выходных токенов."
    )

    def __init__(self, validator: FilterValidator) -> None:
        self._validator = validator

    def summary(self, search_filter: SearchFilter) -> str:
        return "; ".join(
            f"{self.LABELS[name]}: {self._value(getattr(search_filter, name))}" for name in FIELDS
        )

    def draft(self, search_filter: SearchFilter) -> str:
        text = "bot> Черновик: " + self.summary(search_filter)
        missing = self._validator.missing_fields(search_filter)
        if missing:
            text += "\nНужно уточнить: " + ", ".join(self.LABELS[name] for name in missing) + "."
        else:
            if all(getattr(search_filter, name).state == "any" for name in FIELDS):
                text += "\nФильтр пропускает все корректные объявления."
            text += "\nДля активации: /confirm."
        return text

    def match(self, message: SourceMessage, version: int) -> str:
        listing = message.listing
        details = []
        if listing.rooms is not None:
            details.append(f"{listing.rooms} rooms")
        if listing.area_m2 is not None:
            details.append(f"{listing.area_m2} m²")
        for kind in ("warm", "cold"):
            cents = getattr(listing, f"{kind}_rent_cents")
            if cents is not None:
                details.append(f"{self._money(cents)} EUR {self.VALUES[kind]}")
        if listing.district is not None:
            details.append(listing.district)
        if listing.rental_term is not None:
            details.append(self.VALUES[listing.rental_term])
        if listing.is_exchange is not None:
            details.append("обмен" if listing.is_exchange else "без обмена")
        lines = [
            f"[match] {message.source}/{message.message_id} · filter v{version}",
            " · ".join(details) or "Характеристики неизвестны",
            message.text,
        ]
        if message.url:
            lines.append(message.url)
        return "\n".join(lines)

    def _value(self, field: FilterValue) -> str:
        if field.state == "unknown":
            return "не выяснено"
        if field.state == "any":
            return "неважно"
        value = field.value
        if isinstance(value, NumericRange):
            return self._range(value.min, value.max)
        if isinstance(value, PriceRange):
            lower = self._money(value.min_cents) if value.min_cents is not None else None
            upper = self._money(value.max_cents) if value.max_cents is not None else None
            return f"{self._range(lower, upper)} {self.VALUES.get(value.kind, 'тип не выяснен')}"
        if isinstance(value, tuple):
            return ", ".join(value)
        return self.VALUES.get(value, str(value))

    @staticmethod
    def _range(lower: object, upper: object) -> str:
        parts = []
        if lower is not None:
            parts.append(f"от {lower}")
        if upper is not None:
            parts.append(f"до {upper}")
        return " ".join(parts)

    @staticmethod
    def _money(cents: int) -> str:
        whole, fraction = divmod(cents, 100)
        return str(whole) if fraction == 0 else f"{whole}.{fraction:02d}"
