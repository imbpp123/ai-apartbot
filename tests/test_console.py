import asyncio
import io
import sys
import unittest
from unittest.mock import AsyncMock, Mock, patch

from prompt_toolkit import PromptSession
from prompt_toolkit.application import create_app_session
from prompt_toolkit.input import create_pipe_input
from prompt_toolkit.output.plain_text import PlainTextOutput

from apartbot.adapters.console import ConsoleUI


class ObservedStream(io.StringIO):
    def __init__(self, expected: str, event: asyncio.Event) -> None:
        super().__init__()
        self.expected = expected
        self.event = event
        self.loop = asyncio.get_running_loop()

    def write(self, text: str) -> int:
        result = super().write(text)
        if self.expected in self.getvalue():
            self.loop.call_soon_threadsafe(self.event.set)
        return result


class ConsoleUITests(unittest.IsolatedAsyncioTestCase):
    async def test_read_uses_async_prompt_and_preserves_user_text(self) -> None:
        prompt = Mock()
        prompt.prompt_async = AsyncMock(return_value="  /filter  ")
        ui = ConsoleUI(prompt_session=prompt)

        self.assertEqual(await ui.read(), "  /filter  ")
        prompt.prompt_async.assert_awaited_once_with("you> ")

    async def test_eof_and_keyboard_interrupt_are_returned_to_session(self) -> None:
        for error in (EOFError, KeyboardInterrupt):
            with self.subTest(error=error):
                prompt = Mock()
                prompt.prompt_async = AsyncMock(side_effect=error)
                with self.assertRaises(error):
                    await ConsoleUI(prompt_session=prompt).read()

    async def test_output_and_errors_use_separate_streams(self) -> None:
        stdout, stderr = io.StringIO(), io.StringIO()
        ui = ConsoleUI(stdout=stdout, stderr=stderr)

        ui.show("[match] mock/demo-001")
        ui.error("Source error")

        self.assertEqual(stdout.getvalue(), "[match] mock/demo-001\n")
        self.assertEqual(stderr.getvalue(), "Source error\n")

    async def test_terminal_controls_are_shown_as_text_on_both_streams(self) -> None:
        stdout, stderr = io.StringIO(), io.StringIO()
        ui = ConsoleUI(stdout=stdout, stderr=stderr)
        text = "Квартира\n[bold]\x1b[2J\x1b]0;title\x07\r\t\x00\x7f\x9b31m"
        expected = "Квартира\n[bold]\\x1b[2J\\x1b]0;title\\x07\\x0d\\x09\\x00\\x7f\\x9b31m\n"

        ui.show(text)
        ui.error(text)

        self.assertEqual(stdout.getvalue(), expected)
        self.assertEqual(stderr.getvalue(), expected)

    async def test_no_c0_or_c1_control_except_newline_reaches_output(self) -> None:
        stream = io.StringIO()
        ui = ConsoleUI(stdout=stream)
        ui.show("".join(chr(number) for number in range(160)))

        unsafe_characters = [
            character
            for character in stream.getvalue()
            if character != "\n" and (ord(character) < 32 or 127 <= ord(character) <= 159)
        ]
        self.assertEqual(unsafe_characters, [])

    async def test_context_restores_streams_after_an_exception(self) -> None:
        stdout, stderr = io.StringIO(), io.StringIO()
        with (
            patch.object(sys, "stdout", stdout),
            patch.object(sys, "stderr", stderr),
            create_app_session(output=PlainTextOutput(stdout)),
        ):
            with self.assertRaisesRegex(ValueError, "test failure"):
                with ConsoleUI():
                    self.assertIsNot(sys.stdout, stdout)
                    raise ValueError("test failure")

            self.assertIs(sys.stdout, stdout)
            self.assertIs(sys.stderr, stderr)

    async def test_default_error_stream_stays_stderr_with_stdout_patch(self) -> None:
        stdout, stderr = io.StringIO(), io.StringIO()
        with (
            patch.object(sys, "stdout", stdout),
            patch.object(sys, "stderr", stderr),
            create_app_session(output=PlainTextOutput(stdout)),
        ):
            with ConsoleUI() as ui:
                ui.show("Status")
                ui.error("Technical error")

        self.assertEqual(stdout.getvalue(), "Status\n")
        self.assertEqual(stderr.getvalue(), "Technical error\n")

    async def test_notification_and_error_keep_partially_typed_input(self) -> None:
        shown = asyncio.Event()
        stdout = ObservedStream("[match] new listing", shown)
        stderr = io.StringIO()
        typed = asyncio.Event()
        with create_pipe_input() as pipe:
            output = PlainTextOutput(stdout)
            with create_app_session(input=pipe, output=output):
                prompt = PromptSession(input=pipe, output=output)
                prompt.default_buffer.on_text_changed += lambda buffer: (
                    typed.set() if buffer.text == "unfinished " else None
                )
                async with ConsoleUI(prompt_session=prompt, stdout=stdout, stderr=stderr) as ui:
                    read_task = asyncio.create_task(ui.read())
                    try:
                        pipe.send_text("unfinished ")
                        await asyncio.wait_for(typed.wait(), timeout=2)
                        ui.show("[match] new listing")
                        await asyncio.wait_for(shown.wait(), timeout=2)
                        ui.error("Source error")
                        await asyncio.sleep(0)
                        self.assertEqual(prompt.default_buffer.text, "unfinished ")
                        pipe.send_text("input\n")
                        self.assertEqual(
                            await asyncio.wait_for(read_task, timeout=2), "unfinished input"
                        )
                    finally:
                        if not read_task.done():
                            read_task.cancel()
                            await asyncio.gather(read_task, return_exceptions=True)

        self.assertIn("[match] new listing", stdout.getvalue())
        self.assertEqual(stderr.getvalue(), "Source error\n")

    async def test_async_context_flushes_output_during_prompt_shutdown(self) -> None:
        stdout, stderr = io.StringIO(), io.StringIO()
        typed = asyncio.Event()
        read_task = None
        with create_pipe_input() as pipe:
            output = PlainTextOutput(stdout)
            with create_app_session(input=pipe, output=output):
                prompt = PromptSession(input=pipe, output=output)
                prompt.default_buffer.on_text_changed += lambda buffer: typed.set()
                try:
                    async with ConsoleUI(prompt_session=prompt, stdout=stdout, stderr=stderr) as ui:
                        read_task = asyncio.create_task(ui.read())
                        pipe.send_text("pending")
                        await asyncio.wait_for(typed.wait(), timeout=2)
                        ui.show("Final notification")
                        ui.error("Final error")
                        read_task.cancel()
                finally:
                    if read_task is not None:
                        read_task.cancel()
                        await asyncio.gather(read_task, return_exceptions=True)

        self.assertIn("Final notification", stdout.getvalue())
        self.assertNotIn("Final error", stdout.getvalue())
        self.assertEqual(stderr.getvalue(), "Final error\n")

    async def test_cancelling_context_exit_does_not_drop_pending_error(self) -> None:
        stdout, stderr = io.StringIO(), io.StringIO()
        started, release = asyncio.Event(), asyncio.Event()

        async def deferred_output(callback):
            started.set()
            await release.wait()
            callback()

        async def run_session() -> None:
            async with ConsoleUI(stdout=stdout, stderr=stderr) as ui:
                ui.error("Pending error")

        with (
            create_app_session(output=PlainTextOutput(stdout)),
            patch("apartbot.adapters.console.get_app_or_none", return_value=object()),
            patch("apartbot.adapters.console.run_in_terminal", side_effect=deferred_output),
        ):
            original_stdout, original_stderr = sys.stdout, sys.stderr
            session = asyncio.create_task(run_session())
            try:
                await asyncio.wait_for(started.wait(), timeout=2)
                session.cancel()
                await asyncio.sleep(0)
                self.assertFalse(session.done())
                release.set()
                with self.assertRaises(asyncio.CancelledError):
                    await asyncio.wait_for(session, timeout=2)
            finally:
                release.set()
                if not session.done():
                    session.cancel()
                    await asyncio.gather(session, return_exceptions=True)

            self.assertIs(sys.stdout, original_stdout)
            self.assertIs(sys.stderr, original_stderr)
        self.assertEqual(stderr.getvalue(), "Pending error\n")
