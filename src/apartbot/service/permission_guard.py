from copy import deepcopy

from apartbot.domain.filter_models import ApartmentFilter


class PermissionGuard:
    def __init__(self) -> None:
        self._displayed_filter: ApartmentFilter | None = None
        self._revision = 0
        self._approved = False

    def record_displayed_filter(self, apartment_filter: ApartmentFilter, revision: int) -> None:
        """Call only after the application displays the complete filter summary."""
        self.invalidate()
        self._displayed_filter = self._copy_filter(apartment_filter, revision)
        self._revision = revision
        self._approved = False

    def confirm(self, approved: bool) -> None:
        """Record a user response supplied by the application, not a model tool."""
        if type(approved) is not bool:
            self.invalidate()
            raise TypeError("approved must be a boolean")
        if self._displayed_filter is None:
            raise PermissionError("Display the filter summary before confirmation")
        if not approved:
            self.invalidate()
            return
        self._approved = True

    def require_activation(self, apartment_filter: ApartmentFilter, revision: int) -> None:
        if not self._approved:
            raise PermissionError("User permission is required before activation")
        try:
            snapshot = self._copy_filter(apartment_filter, revision)
        except (TypeError, ValueError):
            self.invalidate()
            raise
        if revision != self._revision or snapshot != self._displayed_filter:
            self.invalidate()
            raise PermissionError("Filter changed; display its summary and confirm again")
        self.invalidate()

    def invalidate(self) -> None:
        self._displayed_filter = None
        self._revision = 0
        self._approved = False

    @staticmethod
    def _copy_filter(apartment_filter: ApartmentFilter, revision: int) -> ApartmentFilter:
        if not isinstance(apartment_filter, ApartmentFilter):
            raise TypeError("filter must be an ApartmentFilter")
        if type(revision) is not int or revision < 0:
            raise ValueError("revision must be a non-negative integer")
        snapshot = deepcopy(apartment_filter)
        snapshot.validate()
        return snapshot
