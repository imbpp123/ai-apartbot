from importlib.resources import files
from pathlib import Path


class PromptLoader:
    def __init__(self, path: str | Path | None = None) -> None:
        self._path = Path(path) if path is not None else None

    def load(self) -> str:
        source = (
            self._path
            if self._path is not None
            else files("apartbot.prompts").joinpath("system.txt")
        )
        prompt = source.read_text(encoding="utf-8")
        if not prompt.strip():
            raise ValueError("Model prompt must not be empty")
        return prompt
