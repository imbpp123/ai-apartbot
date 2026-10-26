from __future__ import annotations

import asyncio
import sys
from contextlib import AbstractContextManager
from functools import partial
from types import TracebackType
from typing import TextIO

from prompt_toolkit import PromptSession
from prompt_toolkit.application import get_app_or_none, run_in_terminal
from prompt_toolkit.patch_stdout import patch_stdout


class ConsoleUI:
    """Use an async context to finish pending output before shutdown."""

    def __init__(
        self,
        prompt_session: PromptSession[str] | None = None,
        stdout: TextIO | None = None,
        stderr: TextIO | None = None,
    ) -> None:
        self._prompt_session = prompt_session
        self._stdout = stdout
        self._stderr = stderr
        self._original_stdout: TextIO | None = None
        self._original_stderr: TextIO | None = None
        self._output_context: AbstractContextManager[None] | None = None
        self._pending_output: set[asyncio.Future[None]] = set()

    def __enter__(self) -> ConsoleUI:
        if self._output_context is not None:
            raise RuntimeError("Console UI is already active.")
        self._original_stdout, self._original_stderr = sys.stdout, sys.stderr
        self._output_context = patch_stdout(raw=False)
        self._output_context.__enter__()
        return self

    def __exit__(
        self,
        exception_type: type[BaseException] | None,
        exception: BaseException | None,
        traceback: TracebackType | None,
    ) -> bool | None:
        context = self._output_context
        self._output_context = None
        try:
            if context is not None:
                return context.__exit__(exception_type, exception, traceback)
        finally:
            self._original_stdout = None
            self._original_stderr = None
        return None

    async def __aenter__(self) -> ConsoleUI:
        return self.__enter__()

    async def __aexit__(
        self,
        exception_type: type[BaseException] | None,
        exception: BaseException | None,
        traceback: TracebackType | None,
    ) -> bool | None:
        try:
            pending = asyncio.gather(*self._pending_output, return_exceptions=True)
            try:
                await asyncio.shield(pending)
            except asyncio.CancelledError:
                await pending
                raise
        finally:
            self.__exit__(exception_type, exception, traceback)
        return None

    async def read(self) -> str:
        if self._prompt_session is None:
            self._prompt_session = PromptSession()
        return await self._prompt_session.prompt_async("you> ")

    def show(self, text: str) -> None:
        stream = self._stdout
        if stream is None:
            stream = self._original_stdout or sys.stdout
        self._output(text, stream)

    def error(self, text: str) -> None:
        stream = self._stderr
        if stream is None:
            stream = self._original_stderr or sys.stderr
        self._output(text, stream)

    def _output(self, text: str, stream: TextIO) -> None:
        # Use the original streams because patch_stdout merges stderr into stdout.
        if get_app_or_none() is not None:
            future = asyncio.ensure_future(run_in_terminal(partial(self._write, text, stream)))
            self._pending_output.add(future)
            future.add_done_callback(self._pending_output.discard)
        else:
            self._write(text, stream)

    @staticmethod
    def _write(text: str, stream: TextIO) -> None:
        safe_text = "".join(
            f"\\x{ord(character):02x}"
            if character != "\n" and (ord(character) < 32 or 127 <= ord(character) <= 159)
            else character
            for character in text
        )
        print(safe_text, file=stream, flush=True)
