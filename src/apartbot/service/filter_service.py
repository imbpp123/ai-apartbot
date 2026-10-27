from dataclasses import fields, replace

from apartbot.domain.filter_models import ApartmentFilter, BerlinDistrict, IntRange, RentalPeriod
from apartbot.repository.filter_repository import FilterRepository


class FilterService:
    def __init__(self, repository: FilterRepository) -> None:
        self._repository = repository
        self._prepared_filter: ApartmentFilter | None = None
        self._activation_revision = 0

    @property
    def activation_revision(self) -> int:
        return self._activation_revision

    def read_editable(self) -> ApartmentFilter:
        return self._repository.read_editable()

    def read_active(self) -> ApartmentFilter | None:
        return self._repository.read_active()

    def update_filter(
        self, **changes: RentalPeriod | IntRange | set[BerlinDistrict] | None
    ) -> ApartmentFilter:
        """Replace supplied field values; None removes a condition."""
        current = self._repository.read_editable()
        updated = replace(current, **changes)
        if updated != current:
            self._repository.save_editable(updated)
            self._prepared_filter = None
            self._activation_revision += 1
        return updated

    def prepare_activation(self) -> str:
        """Prepare a snapshot and return the full summary to show to the user."""
        editable = self._repository.read_editable()
        editable.validate()
        periods = {
            None: "no restrictions",
            RentalPeriod.LONG: "long-term",
            RentalPeriod.SHORT: "short-term",
        }
        location = (
            "all of Berlin"
            if editable.location is None
            else ", ".join(sorted(district.value for district in editable.location))
        )
        lines = [
            f"Rental period: {periods[editable.rental_period]}",
            f"Rooms: {self._format_range(editable.rooms)}",
            f"Price (€/month): {self._format_range(editable.price)}",
            f"Location (Bezirk): {location}",
            f"Area (m²): {self._format_range(editable.space)}",
        ]
        if all(getattr(editable, field.name) is None for field in fields(editable)):
            lines.append("You will receive all incoming messages.")
        self._prepared_filter = editable
        self._activation_revision += 1
        return "\n".join(lines)

    def activate_filter(self) -> ApartmentFilter:
        """Store the prepared filter after the caller checks user permission."""
        if self._prepared_filter is None:
            raise RuntimeError("Prepare a filter summary before activation")
        current = self._repository.read_editable()
        current.validate()
        if current != self._prepared_filter:
            self._prepared_filter = None
            raise RuntimeError("Filter changed; prepare a new summary before activation")
        activated = self._prepared_filter
        self._repository.save_active(activated)
        self._prepared_filter = None
        self._activation_revision += 1
        return activated

    @staticmethod
    def _format_range(value: IntRange | None) -> str:
        if value is None:
            return "no restrictions"
        if value.min is None:
            return f"up to {value.max}"
        if value.max is None:
            return f"from {value.min}"
        if value.min == value.max:
            return str(value.min)
        return f"from {value.min} to {value.max}"
