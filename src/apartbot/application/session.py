from __future__ import annotations

import asyncio

from apartbot.application.messages import (
    AssistantError,
    AssistantEvent,
    AssistantReply,
    InputEvent,
    SourceEnded,
    SourceEvent,
)
from apartbot.application.ports import (
    ConversationRepository,
    FilterAssistant,
    FilterRepository,
    MessageSource,
    UserInterface,
)
from apartbot.application.presentation import SessionPresenter
from apartbot.domain.conversation import ConversationMessage, ConversationRole
from apartbot.domain.filters import ActiveFilter, SearchFilter
from apartbot.domain.listings import SourceMessage
from apartbot.domain.matching import ListingMatcher
from apartbot.domain.validation import FilterValidator


class ChatSession:
    MAX_INPUT_LENGTH = 4000
    MAX_REQUESTS = 30

    def __init__(
        self,
        ui: UserInterface,
        assistant: FilterAssistant,
        repository: FilterRepository,
        source: MessageSource,
        conversation_repository: ConversationRepository,
        validator: FilterValidator | None = None,
        matcher: ListingMatcher | None = None,
    ) -> None:
        self._ui = ui
        self._assistant = assistant
        self._repository = repository
        self._source = source
        self._conversation_repository = conversation_repository
        self._validator = validator or FilterValidator()
        self._matcher = matcher or ListingMatcher()
        self._presenter = SessionPresenter(self._validator)
        self._events: asyncio.Queue[InputEvent | AssistantEvent | SourceEvent | SourceEnded] = (
            asyncio.Queue()
        )
        self._assistant_task: asyncio.Task[AssistantReply] | None = None
        self._source_task: asyncio.Task[None] | None = None
        self._input_task: asyncio.Task[None] | None = None
        self._generation = 0
        self._attempts = 0
        self._last_question: str | None = None
        self._seen: set[tuple[str, str]] = set()

    async def run(self) -> None:
        self._ui.show(self._presenter.HELP)
        self._input_task = asyncio.create_task(self._read_input())
        try:
            while True:
                event = await self._events.get()
                if isinstance(event, InputEvent):
                    if event.failed:
                        self._ui.error("Ошибка чтения консоли. Сессия завершена.")
                    if event.text is None or event.text.strip() == "/exit":
                        break
                    self._handle_input(event.text)
                elif isinstance(event, AssistantEvent):
                    self._handle_reply(event)
                elif isinstance(event, SourceEvent):
                    self._handle_message(event.message)
                elif isinstance(event, SourceEnded):
                    if event.failed:
                        self._ui.error("Ошибка источника mock. Поток остановлен.")
                    else:
                        self._ui.show("bot> Источник mock завершён. Диалог остаётся доступным.")
        finally:
            tasks = [
                task
                for task in (self._input_task, self._assistant_task, self._source_task)
                if task is not None
            ]
            for task in tasks:
                if not task.done():
                    task.cancel()
            await asyncio.gather(*tasks, return_exceptions=True)
            self._ui.show("bot> Сессия завершена.")

    async def _read_input(self) -> None:
        try:
            while True:
                text = await self._ui.read()
                self._events.put_nowait(InputEvent(text))
                # Let queued replies and source messages run even for piped input.
                await asyncio.sleep(0)
        except (EOFError, KeyboardInterrupt):
            self._events.put_nowait(InputEvent(None))
        except asyncio.CancelledError:
            raise
        except Exception:
            self._events.put_nowait(InputEvent(None, failed=True))

    def _handle_input(self, raw_text: str) -> None:
        text = raw_text.strip()
        if not text:
            return
        if text.startswith("/"):
            if text == "/help":
                self._ui.show(self._presenter.HELP)
            elif text == "/filter":
                self._show_filter()
            elif text == "/cancel":
                self._cancel()
            elif text == "/confirm":
                self._confirm()
            else:
                self._ui.show("bot> Неизвестная команда.\n" + self._presenter.HELP)
            return
        if len(raw_text) > self.MAX_INPUT_LENGTH:
            self._ui.show("bot> Ввод длиннее 4000 символов. Сократите сообщение.")
        elif self._assistant_task is not None:
            self._ui.show("bot> Дождитесь ответа OpenAI или используйте /cancel.")
        elif self._attempts >= self.MAX_REQUESTS:
            self._ui.show("bot> Лимит 30 запросов исчерпан. Активный поиск продолжает работу.")
        else:
            self._attempts += 1
            generation = self._generation
            draft = self._repository.read().draft
            self._conversation_repository.append(ConversationMessage(ConversationRole.USER, text))
            task = asyncio.create_task(self._assistant.suggest(draft, text, self._last_question))
            self._assistant_task = task
            task.add_done_callback(
                lambda done: self._events.put_nowait(AssistantEvent(generation, done))
            )
            self._ui.show("bot> Ожидаю OpenAI. Локальные команды доступны.")

    def _handle_reply(self, event: AssistantEvent) -> None:
        if event.task is self._assistant_task:
            self._assistant_task = None
        if event.generation != self._generation:
            # Retrieve a late error as well, so asyncio does not log its contents.
            if not event.task.cancelled():
                event.task.exception()
            return
        try:
            reply = event.task.result()
            if not isinstance(reply, AssistantReply) or not isinstance(reply.assistant_text, str):
                raise ValueError("Invalid assistant reply")
            if not reply.assistant_text.strip():
                raise ValueError("Empty assistant text")
            draft = self._validator.apply_updates(self._repository.read().draft, reply.updates)
        except asyncio.CancelledError:
            return
        except AssistantError as error:
            self._ui.error(str(error))
            self._ui.show("bot> Фильтр сохранён без изменений. Повторите или уточните ввод.")
            return
        except ValueError:
            self._ui.error("Ответ OpenAI не прошёл проверку. Изменения не сохранены.")
            self._ui.show("bot> Повторите или уточните ввод.")
            return
        except Exception:
            self._ui.error("Ошибка OpenAI. Фильтр сохранён без изменений. Повторите ввод.")
            return
        self._repository.save_draft(draft)
        self._conversation_repository.append(
            ConversationMessage(ConversationRole.ASSISTANT, reply.assistant_text)
        )
        self._last_question = reply.assistant_text
        self._ui.show("bot> " + reply.assistant_text)
        self._ui.show(self._presenter.draft(draft))
        active = self._repository.read().active
        if active is not None:
            self._ui.show(f"bot> Сейчас работает подтверждённый фильтр v{active.version}.")

    def _show_filter(self) -> None:
        state = self._repository.read()
        if state.active is None:
            self._ui.show("bot> Активного фильтра нет. Поиск не запущен.")
        else:
            self._ui.show(
                f"bot> Активный фильтр v{state.active.version}: "
                + self._presenter.summary(state.active.filter)
            )
        self._ui.show(self._presenter.draft(state.draft))

    def _cancel(self) -> None:
        self._generation += 1
        if self._assistant_task is not None and not self._assistant_task.done():
            self._assistant_task.cancel()
        state = self._repository.read()
        self._repository.save_draft(state.active.filter if state.active else SearchFilter())
        self._conversation_repository.clear()
        self._last_question = None
        self._ui.show("bot> Изменения отменены.")
        self._show_filter()

    def _confirm(self) -> None:
        if self._assistant_task is not None:
            self._ui.show("bot> Дождитесь завершения запроса OpenAI.")
            return
        state = self._repository.read()
        try:
            self._validator.validate_ready(state.draft)
        except ValueError:
            self._ui.show("bot> Черновик нельзя подтвердить.")
            self._ui.show(self._presenter.draft(state.draft))
            return
        if state.active is not None and state.active.filter == state.draft:
            self._ui.show(f"bot> Фильтр v{state.active.version} уже активен. Изменений нет.")
            return
        version = state.active.version + 1 if state.active else 1
        self._repository.activate(ActiveFilter(filter=state.draft, version=version))
        self._ui.show(f"bot> Фильтр v{version} активен. Источник: mock.")
        if self._source_task is None:
            self._source_task = asyncio.create_task(self._read_source())

    async def _read_source(self) -> None:
        try:
            async for message in self._source.stream():
                self._events.put_nowait(SourceEvent(message))
                await asyncio.sleep(0)
        except asyncio.CancelledError:
            raise
        except Exception:
            self._events.put_nowait(SourceEnded(failed=True))
        else:
            self._events.put_nowait(SourceEnded())

    def _handle_message(self, raw_message: object) -> None:
        identity = self._identity(raw_message)
        if identity is not None:
            if identity in self._seen:
                return
            self._seen.add(identity)
        try:
            message = SourceMessage.from_dict(raw_message)
        except (ValueError, TypeError):
            self._ui.error("Некорректное сообщение источника mock пропущено.")
            return
        active = self._repository.read().active
        if active is not None:
            result = self._matcher.match(message.listing, active.filter)
            if result.decision == "match":
                self._ui.show(self._presenter.match(message, active.version))

    @staticmethod
    def _identity(message: object) -> tuple[str, str] | None:
        if not isinstance(message, dict):
            return None
        source, message_id = message.get("source"), message.get("message_id")
        if (
            isinstance(source, str)
            and source.strip()
            and isinstance(message_id, str)
            and message_id.strip()
        ):
            return source, message_id
        return None
