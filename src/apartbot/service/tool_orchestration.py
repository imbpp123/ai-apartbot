from dataclasses import asdict, fields

from apartbot.domain.filter_models import ApartmentFilter, BerlinDistrict, IntRange, RentalPeriod
from apartbot.service.filter_service import FilterService
from apartbot.service.permission_guard import PermissionGuard


class ToolOrchestration:
    def __init__(self, service: FilterService, guard: PermissionGuard, max_calls: int = 6) -> None:
        if type(max_calls) is not int or max_calls < 1:
            raise ValueError("max_calls must be a positive integer")
        self._service = service
        self._guard = guard
        self._max_calls = max_calls
        self._calls_used = 0
        self._summary: str | None = None
        self._summary_filter: ApartmentFilter | None = None
        self._summary_revision = 0

    @property
    def confirmation_pending(self) -> bool:
        if self._summary is None:
            return False
        try:
            self._check_summary()
        except PermissionError:
            return False
        return True

    def begin_turn(self) -> None:
        """Reset the tool budget when the application accepts a new user message."""
        self._calls_used = 0

    def record_summary_displayed(self, summary: str) -> None:
        """Call after displaying the exact summary returned by prepare_activation."""
        if not isinstance(summary, str) or summary != self._summary:
            self._clear_permission()
            raise PermissionError("Display the current complete filter summary")
        snapshot = self._check_summary()
        self._guard.record_displayed_filter(snapshot, self._summary_revision)

    def confirm_activation(self, approved: bool) -> None:
        """Accept only the application's user response; this method is not a tool."""
        self._check_summary()
        self._guard.confirm(approved)
        if not approved:
            self._clear_permission()

    def execute(self, tool_name: str, arguments: dict[str, object]) -> dict[str, object]:
        if self._calls_used >= self._max_calls:
            return self._error("call_limit", "Tool call limit reached for this user turn")
        self._calls_used += 1
        try:
            if not isinstance(tool_name, str) or not isinstance(arguments, dict):
                raise TypeError("Tool name must be a string and arguments must be an object")
            if tool_name not in (
                "read_filter",
                "save_filter",
                "prepare_activation",
                "activate_filter",
            ):
                return self._error("unknown_tool", "Unknown tool")
            if tool_name != "save_filter" and arguments:
                raise ValueError(f"{tool_name} accepts no arguments")
            result = self._execute_tool(tool_name, arguments)
            return {"ok": True, "result": result}
        except PermissionError as error:
            return self._error("permission_denied", str(error))
        except (TypeError, ValueError) as error:
            return self._error("invalid_arguments", str(error))
        except RuntimeError as error:
            self._clear_permission()
            return self._error("execution_error", str(error))
        except Exception:
            self._clear_permission()
            return self._error("execution_error", "Tool execution failed")

    def _execute_tool(self, tool_name: str, arguments: dict[str, object]) -> object:
        if tool_name == "read_filter":
            return {
                "editable": self._serialize_filter(self._service.read_editable()),
                "active": self._serialize_filter(self._service.read_active()),
            }
        if tool_name == "save_filter":
            changes = self._parse_updates(arguments)
            revision = self._service.activation_revision
            updated = self._service.update_filter(**changes)
            if self._service.activation_revision != revision:
                self._clear_permission()
            return self._serialize_filter(updated)
        if tool_name == "prepare_activation":
            self._clear_permission()
            summary = self._service.prepare_activation()
            self._summary_filter = self._service.read_editable()
            self._summary_revision = self._service.activation_revision
            self._summary = summary
            return {"summary": summary, "filter": self._serialize_filter(self._summary_filter)}
        snapshot = self._check_summary()
        self._guard.require_activation(snapshot, self._summary_revision)
        try:
            return self._serialize_filter(self._service.activate_filter())
        finally:
            self._clear_permission()

    def _check_summary(self) -> ApartmentFilter:
        if (
            self._summary_filter is None
            or self._summary_revision != self._service.activation_revision
            or self._summary_filter != self._service.read_editable()
        ):
            self._clear_permission()
            raise PermissionError("Prepare and display a new filter summary")
        return self._summary_filter

    def _clear_permission(self) -> None:
        self._guard.invalidate()
        self._summary = None
        self._summary_filter = None
        self._summary_revision = 0

    @staticmethod
    def _parse_updates(arguments: dict[str, object]) -> dict:
        allowed = {field.name for field in fields(ApartmentFilter)}
        if any(not isinstance(name, str) for name in arguments):
            raise TypeError("Tool argument names must be strings")
        unknown = arguments.keys() - allowed
        if unknown:
            raise ValueError("Unknown filter fields: " + ", ".join(sorted(unknown)))
        changes = {}
        for name, value in arguments.items():
            if value is None:
                changes[name] = None
            elif name == "rental_period":
                if not isinstance(value, str):
                    raise TypeError("rental_period must be a string or null")
                changes[name] = RentalPeriod(value)
            elif name == "location":
                if not isinstance(value, list):
                    raise TypeError("location must be an array of district names or null")
                if not value:
                    raise ValueError("location must contain at least one district")
                if any(not isinstance(district, str) for district in value):
                    raise TypeError("District names must be strings")
                changes[name] = {BerlinDistrict(district) for district in value}
            else:
                if not isinstance(value, dict):
                    raise TypeError(f"{name} must be a range object or null")
                changes[name] = IntRange(**value)
        return changes

    @staticmethod
    def _serialize_filter(apartment_filter: ApartmentFilter | None) -> dict | None:
        if apartment_filter is None:
            return None
        result = asdict(apartment_filter)
        result["rental_period"] = (
            apartment_filter.rental_period.value
            if apartment_filter.rental_period is not None
            else None
        )
        result["location"] = (
            sorted(district.value for district in apartment_filter.location)
            if apartment_filter.location is not None
            else None
        )
        return result

    @staticmethod
    def _error(code: str, message: str) -> dict[str, object]:
        return {"ok": False, "error": {"code": code, "message": message}}
