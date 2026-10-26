# Tech Stack

- Language: Python 3.11+.
- OpenAI integration: the official OpenAI Python SDK (`openai` 2.x), async Responses API
  with strict Structured Outputs. Model: explicit `OPENAI_MODEL`, no default.
- Console: `prompt_toolkit` 3.x for async input and prompt restoration.
- Concurrency: standard library `asyncio`, one process.
- Tests: standard library `unittest`; coverage: `coverage` 7.x.
- Lint and format: `ruff`; package build: `hatchling`.

Dependency ranges and the CLI entry point are defined in [pyproject.toml](../pyproject.toml).
Setup and checks are described in [README](../README.md).
