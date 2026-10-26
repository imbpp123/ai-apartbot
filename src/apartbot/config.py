import os
from collections.abc import Mapping
from dataclasses import dataclass, field


class ConfigurationError(ValueError):
    pass


@dataclass(frozen=True, slots=True)
class Settings:
    api_key: str = field(repr=False)
    model: str

    @classmethod
    def from_env(cls, environ: Mapping[str, str] | None = None) -> "Settings":
        values = os.environ if environ is None else environ
        api_key = values.get("OPENAI_API_KEY", "").strip()
        model = values.get("OPENAI_MODEL", "").strip()
        missing = []
        if not api_key:
            missing.append("OPENAI_API_KEY")
        if not model:
            missing.append("OPENAI_MODEL")
        if missing:
            raise ConfigurationError("Задайте переменные окружения: " + ", ".join(missing))
        return cls(api_key=api_key, model=model)
