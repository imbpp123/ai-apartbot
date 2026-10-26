from dataclasses import replace

from apartbot.domain.filters import ActiveFilter, FilterState, SearchFilter


class InMemoryFilterRepository:
    def __init__(self) -> None:
        self._state = FilterState()

    def read(self) -> FilterState:
        return self._state

    def save_draft(self, draft: SearchFilter) -> None:
        self._state = replace(self._state, draft=draft)

    def activate(self, active: ActiveFilter) -> None:
        self._state = FilterState(draft=active.filter, active=active)
