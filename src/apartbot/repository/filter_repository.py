from copy import deepcopy

from apartbot.domain.filter_models import ApartmentFilter


class FilterRepository:
    def __init__(self) -> None:
        self._editable = ApartmentFilter()
        self._active: ApartmentFilter | None = None

    def read_editable(self) -> ApartmentFilter:
        return deepcopy(self._editable)

    def save_editable(self, apartment_filter: ApartmentFilter) -> None:
        self._editable = self._copy_filter(apartment_filter)

    def read_active(self) -> ApartmentFilter | None:
        return deepcopy(self._active)

    def save_active(self, apartment_filter: ApartmentFilter) -> None:
        self._active = self._copy_filter(apartment_filter)

    @staticmethod
    def _copy_filter(apartment_filter: ApartmentFilter) -> ApartmentFilter:
        if not isinstance(apartment_filter, ApartmentFilter):
            raise TypeError("filter must be an ApartmentFilter")
        copied_filter = deepcopy(apartment_filter)
        copied_filter.validate()
        return copied_filter
