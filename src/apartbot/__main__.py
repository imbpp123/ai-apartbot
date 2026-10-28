import argparse
import os
import sys

from openai import OpenAI, OpenAIError

from apartbot.adapters.console import ConsoleUI
from apartbot.adapters.model_client import ModelClient
from apartbot.repository.conversation_repository import ConversationRepository
from apartbot.repository.filter_repository import FilterRepository
from apartbot.service.chat_session import ChatSession
from apartbot.service.filter_service import FilterService
from apartbot.service.permission_guard import PermissionGuard
from apartbot.service.tool_orchestration import ToolOrchestration


def run_program() -> int:
    api_key = os.environ.get("OPENAI_API_KEY", "").strip()
    model = os.environ.get("OPENAI_MODEL", "").strip()
    if not api_key:
        raise ValueError("Set OPENAI_API_KEY before starting Apartbot")
    if not model:
        raise ValueError("Set OPENAI_MODEL before starting Apartbot")
    with OpenAI(api_key=api_key, timeout=30.0, max_retries=0) as client:
        model_client = ModelClient(model, client)
        service = FilterService(FilterRepository())
        tools = ToolOrchestration(service, PermissionGuard())
        ChatSession(model_client, tools, ConversationRepository(), ConsoleUI()).run()
    return 0


def main(argv: list[str] | None = None) -> int:
    parser = argparse.ArgumentParser(
        description="Configure and activate a Berlin apartment filter."
    )
    parser.add_argument("command", nargs="?", choices=("chat",), default="chat")
    parser.parse_args(argv)
    try:
        return run_program()
    except (ValueError, OSError, OpenAIError) as error:
        print(f"Error: {error}", file=sys.stderr)
        return 1


if __name__ == "__main__":
    sys.exit(main())
