import json

from apartbot.adapters.console import ConsoleUI
from apartbot.adapters.model_client import ModelClient, ModelClientError
from apartbot.domain.conversation_models import ConversationMessage, ConversationRole
from apartbot.repository.conversation_repository import ConversationRepository
from apartbot.service.tool_orchestration import ToolOrchestration


class ChatSession:
    def __init__(
        self,
        model: ModelClient,
        tools: ToolOrchestration,
        conversation: ConversationRepository,
        ui: ConsoleUI,
        max_rounds: int = 8,
    ) -> None:
        if type(max_rounds) is not int or max_rounds < 1:
            raise ValueError("max_rounds must be a positive integer")
        self._model = model
        self._tools = tools
        self._conversation = conversation
        self._ui = ui
        self._max_rounds = max_rounds

    def run(self) -> None:
        self._ui.write("Apartbot: describe your filter. Use /help or /exit.")
        try:
            while True:
                pending = self._tools.confirmation_pending
                prompt = "Activate this filter? [yes/no, or type changes]: " if pending else "You: "
                text = self._ui.read(prompt).strip()
                if text == "/exit":
                    break
                if text == "/help":
                    self._ui.write(
                        "Describe or change your filter. All fields are optional. "
                        "After the complete summary, answer yes to activate, no to refuse, "
                        "or enter changes. /exit ends the session."
                    )
                    continue
                if not text:
                    self._ui.write("Please enter a message.")
                    continue
                if text.startswith("/"):
                    self._ui.write("Unknown command. Use /help or /exit.")
                    continue
                self._handle_message(text)
        except (EOFError, KeyboardInterrupt):
            pass
        self._ui.write("Goodbye.")

    def _handle_message(self, text: str) -> None:
        self._conversation.append(ConversationMessage(ConversationRole.USER, text))
        self._tools.begin_turn()
        answer = text.casefold()
        if self._tools.confirmation_pending and answer in ("yes", "y", "no", "n"):
            approved = answer in ("yes", "y")
            self._tools.confirm_activation(approved)
            if not approved:
                self._say("Filter was not activated. You can change its conditions.")
                return
            result = self._tools.execute("activate_filter", {})
            if result["ok"]:
                self._say("Filter activated.")
            else:
                self._say("Activation failed: " + result["error"]["message"])
            return
        try:
            self._run_model_turn()
        except ModelClientError as error:
            self._ui.write(str(error))

    def _run_model_turn(self) -> None:
        history = self._conversation.read()
        context = []
        seen_calls = set()
        summary_displayed = False
        for _ in range(self._max_rounds):
            reply = self._model.respond(history, context)
            if not reply.calls:
                if not (summary_displayed and self._tools.confirmation_pending):
                    self._say(reply.text)
                return
            if any(call.call_id in seen_calls for call in reply.calls):
                raise ModelClientError("OpenAI repeated a tool call identifier.")
            context.extend(reply.output)
            for call in reply.calls:
                seen_calls.add(call.call_id)
                result = self._tools.execute(call.name, call.arguments)
                context.append(
                    {
                        "type": "function_call_output",
                        "call_id": call.call_id,
                        "output": json.dumps(result, ensure_ascii=False),
                    }
                )
                if result["ok"] and call.name == "prepare_activation":
                    summary = result["result"]["summary"]
                    self._say(summary)
                    self._tools.record_summary_displayed(summary)
                    summary_displayed = True
                if not result["ok"] and result["error"]["code"] == "call_limit":
                    self._say("Tool call limit reached. Please send another message.")
                    return
        self._say("Model tool round limit reached. Please send another message.")

    def _say(self, text: str) -> None:
        message = ConversationMessage(ConversationRole.AGENT, text)
        self._ui.write(message.content)
        self._conversation.append(message)
