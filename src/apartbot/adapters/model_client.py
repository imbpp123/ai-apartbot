import json
from copy import deepcopy
from dataclasses import dataclass

from openai import OpenAI, OpenAIError
from openai.types.responses import Response

from apartbot.domain.conversation_models import ConversationMessage, ConversationRole
from apartbot.prompts.loader import PromptLoader
from apartbot.service.tool_definitions import TOOLS


class ModelClientError(RuntimeError):
    pass


@dataclass
class ToolCall:
    call_id: str
    name: str
    arguments: dict[str, object]


@dataclass
class ModelReply:
    text: str
    calls: list[ToolCall]
    output: list[dict[str, object]]


class ModelClient:
    def __init__(
        self,
        model: str,
        client: OpenAI,
        prompt_loader: PromptLoader | None = None,
        max_output_tokens: int = 4096,
    ) -> None:
        if not isinstance(model, str) or not model.strip():
            raise ValueError("model must be a non-empty string")
        if type(max_output_tokens) is not int or max_output_tokens < 1:
            raise ValueError("max_output_tokens must be a positive integer")
        self._model = model.strip()
        self._client = client
        self._prompt = (prompt_loader if prompt_loader is not None else PromptLoader()).load()
        self._max_output_tokens = max_output_tokens

    def respond(
        self, history: list[ConversationMessage], context: list[dict[str, object]] | None = None
    ) -> ModelReply:
        if not history:
            raise ValueError("Conversation history must not be empty")
        inputs = []
        for message in history:
            message.validate()
            role = "user" if message.role == ConversationRole.USER else "assistant"
            inputs.append({"role": role, "content": message.content})
        inputs.extend(deepcopy(context) if context is not None else [])
        try:
            response = self._client.responses.create(
                model=self._model,
                instructions=self._prompt,
                input=inputs,
                tools=deepcopy(TOOLS),
                parallel_tool_calls=False,
                store=False,
                max_output_tokens=self._max_output_tokens,
            )
        except OpenAIError as error:
            raise ModelClientError("OpenAI request failed. Please try again.") from error
        try:
            return self._parse_response(response)
        except (AttributeError, TypeError, ValueError) as error:
            raise ModelClientError("OpenAI returned an invalid or incomplete response.") from error

    @staticmethod
    def _parse_response(response: Response) -> ModelReply:
        if response.status != "completed" or response.error is not None:
            raise ValueError("Response did not complete")
        if not isinstance(response.output, list) or not response.output:
            raise ValueError("Response output is missing")
        calls = []
        parts = []
        call_ids = set()
        for item in response.output:
            if item.type == "reasoning":
                continue
            if item.status not in (None, "completed"):
                raise ValueError("Output item did not complete")
            if item.type == "function_call":
                if (
                    not isinstance(item.call_id, str)
                    or not item.call_id.strip()
                    or item.call_id in call_ids
                    or not isinstance(item.name, str)
                    or not item.name.strip()
                ):
                    raise ValueError("Invalid function call")
                arguments = json.loads(item.arguments)
                if not isinstance(arguments, dict):
                    raise ValueError("Function arguments must be an object")
                call_ids.add(item.call_id)
                calls.append(ToolCall(item.call_id, item.name, arguments))
            elif item.type == "message":
                if item.role != "assistant" or not isinstance(item.content, list):
                    raise ValueError("Invalid assistant message")
                for content in item.content:
                    if content.type == "output_text":
                        text = content.text
                    elif content.type == "refusal":
                        text = content.refusal
                    else:
                        raise ValueError("Unsupported message content")
                    if not isinstance(text, str):
                        raise ValueError("Message text must be a string")
                    parts.append(text)
            else:
                raise ValueError("Unsupported response output")
        text = "\n".join(parts)
        if not calls and not text.strip():
            raise ValueError("Response has no text or function calls")
        output = [item.model_dump(mode="json", exclude_none=True) for item in response.output]
        return ModelReply(text, calls, output)
