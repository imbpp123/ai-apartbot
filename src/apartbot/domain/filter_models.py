from dataclasses import dataclass
from enum import StrEnum


class RentalPeriod(StrEnum):
    LONG = "long"
    SHORT = "short"


class BerlinDistrict(StrEnum):
    MITTE = "Mitte"
    FRIEDRICHSHAIN_KREUZBERG = "Friedrichshain-Kreuzberg"
    PANKOW = "Pankow"
    CHARLOTTENBURG_WILMERSDORF = "Charlottenburg-Wilmersdorf"
    SPANDAU = "Spandau"
    STEGLITZ_ZEHLENDORF = "Steglitz-Zehlendorf"
    TEMPELHOF_SCHOENEBERG = "Tempelhof-Schöneberg"
    NEUKOELLN = "Neukölln"
    TREPTOW_KOEPENICK = "Treptow-Köpenick"
    MARZAHN_HELLERSDORF = "Marzahn-Hellersdorf"
    LICHTENBERG = "Lichtenberg"
    REINICKENDORF = "Reinickendorf"


@dataclass
class IntRange:
    min: int | None = None
    max: int | None = None

    def __post_init__(self) -> None:
        self.validate()

    def validate(self) -> None:
        for name, bound in (("min", self.min), ("max", self.max)):
            if bound is not None and type(bound) is not int:
                raise TypeError(f"{name} must be an integer or None")
        if self.min is None and self.max is None:
            raise ValueError("A range must have at least one bound")
        if self.min is not None and self.max is not None and self.min > self.max:
            raise ValueError("min must not exceed max")


@dataclass
class ApartmentFilter:
    rental_period: RentalPeriod | None = None
    rooms: IntRange | None = None
    price: IntRange | None = None
    location: set[BerlinDistrict] | None = None
    space: IntRange | None = None

    def __post_init__(self) -> None:
        self.validate()

    def validate(self) -> None:
        if self.rental_period is not None and not isinstance(self.rental_period, RentalPeriod):
            raise TypeError("rental_period must be a RentalPeriod or None")

        for name, minimum in (("rooms", 1), ("price", 0), ("space", 1)):
            value = getattr(self, name)
            if value is None:
                continue
            if not isinstance(value, IntRange):
                raise TypeError(f"{name} must be an IntRange or None")
            value.validate()
            for bound in (value.min, value.max):
                if bound is not None and bound < minimum:
                    raise ValueError(f"{name} bounds must be at least {minimum}")

        if self.location is not None:
            if not isinstance(self.location, set):
                raise TypeError("location must be a set of BerlinDistrict values or None")
            if not self.location:
                raise ValueError("location must contain at least one district")
            if any(not isinstance(district, BerlinDistrict) for district in self.location):
                raise TypeError("location must contain only BerlinDistrict values")
