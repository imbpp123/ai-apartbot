import io
import unittest
from unittest.mock import AsyncMock, Mock, patch

from apartbot.__main__ import CommandLine
from apartbot.bootstrap import Application
from apartbot.config import Settings
from apartbot.repository.in_memory_conversation_repository import InMemoryConversationRepository
from apartbot.repository.in_memory_filter_repository import InMemoryFilterRepository


class CommandLineTests(unittest.TestCase):
    def test_missing_config_has_nonzero_status_and_no_api_call(self):
        stderr = io.StringIO()
        with (
            patch.dict("os.environ", {}, clear=True),
            patch("sys.stderr", stderr),
            patch("apartbot.__main__.Application") as application,
        ):
            self.assertEqual(2, CommandLine().run(["chat"]))
        application.assert_not_called()
        self.assertIn("OPENAI_API_KEY", stderr.getvalue())

    def test_chat_runs_with_explicit_configuration(self):
        settings = Settings(api_key="test-key", model="test-model")
        with (
            patch("apartbot.__main__.Settings.from_env", return_value=settings),
            patch("apartbot.__main__.Application") as application,
        ):
            application.return_value.run = AsyncMock()
            self.assertEqual(0, CommandLine().run(["chat"]))
        application.return_value.run.assert_awaited_once_with(settings)

    def test_keyboard_interrupt_does_not_show_traceback(self):
        with (
            patch("apartbot.__main__.Settings.from_env", return_value=Settings("key", "model")),
            patch("apartbot.__main__.Application") as application,
        ):
            application.return_value.run = AsyncMock(side_effect=KeyboardInterrupt)
            self.assertEqual(0, CommandLine().run(["chat"]))

    def test_invalid_command_and_help_do_not_read_environment(self):
        for args, code in ((["invalid"], 2), (["--help"], 0), ([], 2)):
            with (
                self.subTest(args=args),
                patch("sys.stderr", io.StringIO()),
                patch("sys.stdout", io.StringIO()),
                patch("apartbot.__main__.Settings.from_env") as settings,
                self.assertRaises(SystemExit) as error,
            ):
                CommandLine().run(args)
            self.assertEqual(code, error.exception.code)
            settings.assert_not_called()


class BootstrapTests(unittest.IsolatedAsyncioTestCase):
    async def test_sdk_limits_and_resource_cleanup_are_configured(self):
        client = AsyncMock()
        ui = Mock()
        with (
            patch("apartbot.bootstrap.AsyncOpenAI") as client_factory,
            patch("apartbot.bootstrap.ConsoleUI") as ui_factory,
            patch("apartbot.bootstrap.OpenAIFilterAssistant") as assistant_factory,
            patch("apartbot.bootstrap.ChatSession") as session_factory,
        ):
            client_factory.return_value.__aenter__.return_value = client
            ui_factory.return_value.__aenter__ = AsyncMock(return_value=ui)
            ui_factory.return_value.__aexit__ = AsyncMock(return_value=False)
            session_factory.return_value.run = AsyncMock()
            await Application().run(Settings("test-key", "test-model"))
        client_factory.assert_called_once_with(api_key="test-key", timeout=30.0, max_retries=0)
        assistant_factory.assert_called_once_with(client=client, model="test-model")
        session_factory.assert_called_once()
        dependencies = session_factory.call_args.kwargs
        self.assertIs(dependencies["ui"], ui)
        self.assertIs(dependencies["assistant"], assistant_factory.return_value)
        self.assertIsInstance(dependencies["repository"], InMemoryFilterRepository)
        self.assertIsInstance(
            dependencies["conversation_repository"], InMemoryConversationRepository
        )
        session_factory.return_value.run.assert_awaited_once()
        client_factory.return_value.__aexit__.assert_awaited_once()
        ui_factory.return_value.__aexit__.assert_awaited_once()

    async def test_resources_close_when_session_fails(self):
        with (
            patch("apartbot.bootstrap.AsyncOpenAI") as client_factory,
            patch("apartbot.bootstrap.ConsoleUI") as ui_factory,
            patch("apartbot.bootstrap.ChatSession") as session_factory,
        ):
            ui_factory.return_value.__aenter__ = AsyncMock()
            ui_factory.return_value.__aexit__ = AsyncMock(return_value=False)
            session_factory.return_value.run = AsyncMock(side_effect=RuntimeError("failure"))
            with self.assertRaisesRegex(RuntimeError, "failure"):
                await Application().run(Settings("test-key", "test-model"))
        client_factory.return_value.__aexit__.assert_awaited_once()
        ui_factory.return_value.__aexit__.assert_awaited_once()
