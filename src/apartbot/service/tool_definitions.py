from copy import deepcopy

from apartbot.domain.filter_models import BerlinDistrict, RentalPeriod

_NO_ARGUMENTS = {
    "type": "object",
    "properties": {},
    "required": [],
    "additionalProperties": False,
}

_FILTER_PROPERTIES = {
    "rental_period": {
        "type": ["string", "null"],
        "enum": [period.value for period in RentalPeriod] + [None],
        "description": "Rental category stated in the listing. Null removes the condition.",
    },
    "location": {
        "type": ["array", "null"],
        "items": {"type": "string", "enum": [district.value for district in BerlinDistrict]},
        "minItems": 1,
        "description": (
            "Administrative districts (Bezirk). Any selected district can match. "
            "Null means all of Berlin."
        ),
    },
    **{
        name: {
            "type": ["object", "null"],
            "description": description,
            "properties": {
                "min": {"type": ["integer", "null"], "minimum": minimum},
                "max": {"type": ["integer", "null"], "minimum": minimum},
            },
            "required": [],
            "additionalProperties": False,
            "anyOf": [
                {"type": "null"},
                {"required": ["min"], "properties": {"min": {"type": "integer"}}},
                {"required": ["max"], "properties": {"max": {"type": "integer"}}},
            ],
        }
        for name, minimum, description in (
            (
                "rooms",
                1,
                "Inclusive room range in positive whole numbers. Set at least one bound; "
                "min must not exceed max. This replaces the whole range. Null removes it.",
            ),
            (
                "price",
                0,
                "Inclusive monthly rent range in whole euros, starting at zero. "
                "Set at least one bound; min must not exceed max. "
                "This replaces the whole range. Null removes it.",
            ),
            (
                "space",
                1,
                "Inclusive area range in positive whole square meters. Set at least one bound; "
                "min must not exceed max. This replaces the whole range. Null removes it.",
            ),
        )
    },
}

TOOLS: list[dict[str, object]] = [
    {
        "type": "function",
        "name": "read_filter",
        "description": (
            "Read the editable and active apartment filters. "
            "An absent active filter is null; an empty active filter has all fields set to null."
        ),
        "parameters": deepcopy(_NO_ARGUMENTS),
        "strict": True,
    },
    {
        "type": "function",
        "name": "save_filter",
        "description": (
            "Update only the supplied fields of the editable filter. "
            "Omitted fields keep their saved values. Null removes a condition. "
            "The previous active filter stays in use. Changed conditions require "
            "a new summary and new user permission before activation."
        ),
        "parameters": {
            "type": "object",
            "properties": _FILTER_PROPERTIES,
            "required": [],
            "additionalProperties": False,
        },
        # Strict mode would require every field and remove partial update semantics.
        "strict": False,
    },
    {
        "type": "function",
        "name": "prepare_activation",
        "description": (
            "Prepare an activation snapshot and return the complete saved filter summary. "
            "The application must display this exact summary and ask the user for permission. "
            "Calling this tool does not grant permission to activate."
        ),
        "parameters": deepcopy(_NO_ARGUMENTS),
        "strict": True,
    },
    {
        "type": "function",
        "name": "activate_filter",
        "description": (
            "Activate the prepared filter only after the application has displayed its summary "
            "and recorded user permission. Permission is used once. "
            "This tool accepts no confirmation arguments and cannot grant permission."
        ),
        "parameters": deepcopy(_NO_ARGUMENTS),
        "strict": True,
    },
]
