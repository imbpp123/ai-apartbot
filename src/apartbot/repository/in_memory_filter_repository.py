from copy import deepcopy

from apartbot.domain.filters import ActiveFilter, FilterState, SearchFilter


class InMemoryFilterRepository:
    def __init__(self) -> None:
        self._state = FilterState()

    def read(self) -> FilterState:
        return deepcopy(self._state)

    def save_draft(self, draft: SearchFilter) -> None:
        self._state.draft = deepcopy(draft)

    def activate(self, active: ActiveFilter) -> None:
        self._state = FilterState(draft=deepcopy(active.filter), active=deepcopy(active))
