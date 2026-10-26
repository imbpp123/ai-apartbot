import asyncio
import unittest
from dataclasses import FrozenInstanceError, replace
from decimal import Decimal

from apartbot.adapters.memory_repository import InMemoryFilterRepository
from apartbot.adapters.mock_source import MockMessageSource
from apartbot.application.messages import AssistantError, AssistantReply
from apartbot.application.session import ChatSession
from apartbot.domain.filters import (
    FIELDS,
    ActiveFilter,
    FilterUpdate,
    FilterValue,
    NumericRange,
    PriceRange,
    SearchFilter,
)


class QueueUI:
    def __init__(self):
        self.inputs = asyncio.Queue()
        self.outputs = []
        self.errors = []
        self.changed = asyncio.Queue()

    async def read(self):
        text = await self.inputs.get()
        if isinstance(text, BaseException):
            raise text
        return text

    def show(self, text):
        self.outputs.append(text)
        self.changed.put_nowait(text)

    def error(self, text):
        self.errors.append(text)
        self.changed.put_nowait(text)

    async def wait(self, text):
        async with asyncio.timeout(3):
            while True:
                value = await self.changed.get()
                if text in value:
                    return value


class QueueAssistant:
    def __init__(self):
        self.answers = asyncio.Queue()
        self.calls = []
        self.started = asyncio.Queue()
        self.cancelled = asyncio.Event()

    async def suggest(self, draft, message, last_question):
        self.calls.append((draft, message, last_question))
        self.started.put_nowait(message)
        try:
            answer = await self.answers.get()
            if isinstance(answer, Exception):
                raise answer
            return answer
        except asyncio.CancelledError:
            self.cancelled.set()
            raise


class QueueSource:
    END = object()

    def __init__(self):
        self.events = asyncio.Queue()
        self.started = asyncio.Event()
        self.closed = asyncio.Event()
        self.starts = 0

    async def stream(self):
        self.starts += 1
        self.started.set()
        try:
            while True:
                value = await self.events.get()
                if value is self.END:
                    break
                if isinstance(value, Exception):
                    raise value
                yield value
        finally:
            self.closed.set()


class SessionTests(unittest.IsolatedAsyncioTestCase):
    async def asyncSetUp(self):
        self.ui = QueueUI()
        self.assistant = QueueAssistant()
        self.repository = InMemoryFilterRepository()
        self.source = QueueSource()
        self.session = ChatSession(self.ui, self.assistant, self.repository, self.source)
        self.task = asyncio.create_task(self.session.run())
        await self.ui.wait("Apartbot")

    async def asyncTearDown(self):
        if not self.task.done():
            self.ui.inputs.put_nowait("/exit")
        await asyncio.wait_for(self.task, 3)

    @staticmethod
    def any_updates():
        return tuple(FilterUpdate(name, "any") for name in FIELDS)

    @staticmethod
    def message(message_id="test-001", **changes):
        listing = {
            "rental_term": "long_term",
            "rooms": 2.5,
            "warm_rent_cents": 140000,
            "cold_rent_cents": 120000,
            "area_m2": 60,
            "district": "Mitte",
            "is_exchange": False,
        }
        listing.update(changes)
        return {
            "source": "mock",
            "message_id": message_id,
            "text": "Original listing",
            "url": None,
            "listing": listing,
        }

    async def suggest(self, updates, text="Условия приняты."):
        self.assistant.answers.put_nowait(AssistantReply(text, updates))
        self.ui.inputs.put_nowait("Ищу квартиру")
        await self.ui.wait(text)
        await self.ui.wait("Черновик:")

    async def activate(self):
        await self.suggest(self.any_updates())
        self.ui.inputs.put_nowait("/confirm")
        await self.ui.wait("Фильтр v1 активен")
        await asyncio.wait_for(self.source.started.wait(), 3)

    async def test_local_commands_and_empty_input_do_not_call_llm(self):
        for value in ("", "  ", "/filter", "/confirm", "/cancel", "/wrong", "/help"):
            self.ui.inputs.put_nowait(value)
        await self.ui.wait("Неизвестная команда")
        self.assertEqual([], self.assistant.calls)
        self.assertIsNone(self.repository.read().active)
        self.assertFalse(self.source.started.is_set())

    async def test_input_limit_includes_whitespace_and_accepts_exact_limit(self):
        self.ui.inputs.put_nowait("x" + " " * 4000)
        await self.ui.wait("длиннее 4000")
        self.assertEqual([], self.assistant.calls)
        self.ui.inputs.put_nowait("x" * 4000)
        await asyncio.wait_for(self.assistant.started.get(), 3)
        self.assertEqual(4000, len(self.assistant.calls[0][1]))

    async def test_only_confirm_activates_and_source_starts_once(self):
        await self.suggest(self.any_updates(), "Фильтр активирован")
        self.assertIsNone(self.repository.read().active)
        self.assertFalse(self.source.started.is_set())
        self.assertTrue(any("все корректные" in value for value in self.ui.outputs))
        self.ui.inputs.put_nowait("/confirm")
        await self.ui.wait("Фильтр v1 активен")
        await self.source.started.wait()
        self.ui.inputs.put_nowait("/confirm")
        await self.ui.wait("Изменений нет")
        self.assertEqual(1, self.source.starts)
        self.assertEqual(1, self.repository.read().active.version)

    async def test_edit_cancel_and_new_version_keep_active_filter(self):
        await self.activate()
        original = self.repository.read().active
        update = FilterUpdate("price", "value", PriceRange(max_cents=130000, kind="warm"))
        await self.suggest((update,))
        self.assertEqual(original, self.repository.read().active)
        self.ui.inputs.put_nowait("/cancel")
        await self.ui.wait("Изменения отменены")
        self.assertEqual(original.filter, self.repository.read().draft)
        await self.suggest((update,))
        self.ui.inputs.put_nowait("/confirm")
        await self.ui.wait("Фильтр v2 активен")
        self.assertEqual(2, self.repository.read().active.version)
        self.assertEqual(1, self.source.starts)

    async def test_unknown_and_untyped_price_cannot_be_confirmed(self):
        updates = tuple(update for update in self.any_updates() if update.field != "price")
        await self.suggest(
            updates + (FilterUpdate("price", "value", PriceRange(max_cents=150000)),)
        )
        self.ui.inputs.put_nowait("/confirm")
        await self.ui.wait("нельзя подтвердить")
        self.assertIsNone(self.repository.read().active)
        self.assertEqual(150000, self.repository.read().draft.price.value.max_cents)
        self.assertTrue(any("тип цены Warm/Kalt" in value for value in self.ui.outputs))

    async def test_invalid_update_is_atomic_and_empty_updates_are_valid(self):
        await self.activate()
        before = self.repository.read()
        updates = (
            FilterUpdate("rooms", "value", NumericRange(min=Decimal("2.5"))),
            FilterUpdate("districts", "value", ("Unknown",)),
        )
        self.assistant.answers.put_nowait(AssistantReply("Wrong", updates))
        self.ui.inputs.put_nowait("Измени")
        await self.ui.wait("не прошёл проверку")
        self.assertEqual(before, self.repository.read())
        await self.suggest((), "Уточните запрос")
        self.assertEqual(before, self.repository.read())

    async def test_duplicate_update_and_empty_assistant_text_are_rejected(self):
        before = self.repository.read()
        update = FilterUpdate("rooms", "any")
        for reply in (AssistantReply("Wrong", (update, update)), AssistantReply("", ())):
            self.assistant.answers.put_nowait(reply)
            self.ui.inputs.put_nowait("Запрос")
            await self.ui.wait("не прошёл проверку")
            self.assertEqual(before, self.repository.read())

    async def test_pending_llm_keeps_commands_and_matches_available(self):
        await self.activate()
        self.ui.inputs.put_nowait("Измени цену")
        await self.ui.wait("Ожидаю OpenAI")
        self.ui.inputs.put_nowait("Второй запрос")
        self.ui.inputs.put_nowait("/confirm")
        self.ui.inputs.put_nowait("/filter")
        self.ui.inputs.put_nowait("/help")
        await self.ui.wait("Дождитесь ответа")
        await self.ui.wait("Дождитесь завершения")
        await self.ui.wait("Активный фильтр v1")
        await self.ui.wait("Apartbot")
        self.source.events.put_nowait(self.message())
        await self.ui.wait("[match] mock/test-001 · filter v1")
        self.assertEqual(2, len(self.assistant.calls))

    async def test_cancel_discards_late_response_and_prevents_overlap(self):
        started, cancelled, release = asyncio.Event(), asyncio.Event(), asyncio.Event()

        class LateAssistant:
            async def suggest(inner_self, draft, message, last_question):
                started.set()
                try:
                    await asyncio.Future()
                except asyncio.CancelledError:
                    cancelled.set()
                    await release.wait()
                    return AssistantReply("Late", SessionTests.any_updates())

        self.session._assistant = LateAssistant()
        self.ui.inputs.put_nowait("Начни")
        await started.wait()
        self.ui.inputs.put_nowait("/cancel")
        await cancelled.wait()
        self.ui.inputs.put_nowait("Новый запрос")
        await self.ui.wait("Дождитесь ответа")
        release.set()
        # A local command queues behind the completed task callback.
        await asyncio.sleep(0)
        await asyncio.sleep(0)
        self.ui.inputs.put_nowait("/filter")
        await self.ui.wait("Активного фильтра нет")
        self.assertEqual(SearchFilter(), self.repository.read().draft)
        self.assertFalse(any("Late" in value for value in self.ui.outputs))

    async def test_failures_count_toward_limit_and_keep_active_search(self):
        await self.activate()
        active = self.repository.read().active
        for _ in range(29):
            self.assistant.answers.put_nowait(AssistantError("Safe failure"))
            self.ui.inputs.put_nowait("Retry")
            await self.ui.wait("Safe failure")
        self.ui.inputs.put_nowait("One more")
        await self.ui.wait("Лимит 30")
        self.assertEqual(30, len(self.assistant.calls))
        self.assertEqual(active, self.repository.read().active)
        self.source.events.put_nowait(self.message())
        await self.ui.wait("[match]")

    async def test_unexpected_error_does_not_expose_exception_or_stop_source(self):
        await self.activate()
        self.assistant.answers.put_nowait(RuntimeError("secret-value"))
        self.ui.inputs.put_nowait("Измени")
        await self.ui.wait("Ошибка OpenAI")
        self.assertFalse(any("secret-value" in value for value in self.ui.errors))
        self.source.events.put_nowait(self.message())
        await self.ui.wait("[match]")

    async def test_deduplication_includes_invalid_messages_and_versions(self):
        await self.activate()
        first = self.message()
        self.source.events.put_nowait(first)
        await self.ui.wait("[match]")
        self.source.events.put_nowait(first)
        invalid = {"source": "mock", "message_id": "broken"}
        self.source.events.put_nowait(invalid)
        self.source.events.put_nowait(invalid)
        await self.ui.wait("Некорректное сообщение")
        await self.suggest((FilterUpdate("districts", "value", ("Mitte",)),))
        self.ui.inputs.put_nowait("/confirm")
        await self.ui.wait("Фильтр v2 активен")
        self.source.events.put_nowait(first)
        self.source.events.put_nowait(self.message("new-id"))
        await self.ui.wait("[match] mock/new-id · filter v2")
        self.assertEqual(2, sum("[match]" in value for value in self.ui.outputs))
        self.assertEqual(1, len(self.ui.errors))

    async def test_new_version_applies_to_new_events_only(self):
        await self.activate()
        await self.suggest(
            (FilterUpdate("price", "value", PriceRange(max_cents=130000, kind="warm")),)
        )
        self.source.events.put_nowait(self.message("before"))
        await self.ui.wait("[match] mock/before · filter v1")
        self.ui.inputs.put_nowait("/confirm")
        await self.ui.wait("Фильтр v2 активен")
        self.source.events.put_nowait(self.message("after"))
        self.source.events.put_nowait(self.message("cheap", warm_rent_cents=130000))
        await self.ui.wait("[match] mock/cheap · filter v2")
        self.assertFalse(any("mock/after" in value for value in self.ui.outputs))

    async def test_source_failure_and_end_leave_dialog_available(self):
        await self.activate()
        self.source.events.put_nowait(RuntimeError("source-secret"))
        await self.ui.wait("Ошибка источника")
        self.ui.inputs.put_nowait("/filter")
        await self.ui.wait("Активный фильтр v1")
        self.assertFalse(self.task.done())
        self.assertFalse(any("source-secret" in value for value in self.ui.errors))

    async def test_eof_stops_all_background_tasks(self):
        await self.activate()
        self.ui.inputs.put_nowait("Wait")
        await self.ui.wait("Ожидаю OpenAI")
        self.ui.inputs.put_nowait(EOFError())
        await asyncio.wait_for(self.task, 3)
        self.assertTrue(self.source.closed.is_set())
        self.assertTrue(self.assistant.cancelled.is_set())

    async def test_ctrl_c_stops_without_traceback(self):
        self.ui.inputs.put_nowait(KeyboardInterrupt())
        await asyncio.wait_for(self.task, 3)
        self.assertTrue(self.task.done())
        self.assertEqual([], self.ui.errors)

    async def test_last_question_is_bounded_and_cleared_on_cancel(self):
        await self.suggest((), "Сколько комнат?")
        await self.suggest((), "Какой бюджет?")
        self.assertEqual("Сколько комнат?", self.assistant.calls[-1][2])
        self.ui.inputs.put_nowait("/cancel")
        await self.ui.wait("Изменения отменены")
        await self.suggest(())
        self.assertIsNone(self.assistant.calls[-1][2])

    async def test_full_scenario_with_real_mock_and_fake_llm(self):
        class FastClock:
            async def sleep(inner_self, delay):
                await asyncio.sleep(0)

        self.session._source = MockMessageSource(sleep=FastClock().sleep)
        updates = (
            FilterUpdate("rental_term", "value", "long_term"),
            FilterUpdate("rooms", "value", NumericRange(min=Decimal("2"))),
            FilterUpdate("price", "value", PriceRange(max_cents=150000, kind="warm")),
            FilterUpdate("area", "any"),
            FilterUpdate("districts", "value", ("Mitte",)),
            FilterUpdate("exchange", "value", "exclude"),
        )
        await self.suggest(updates)
        self.ui.inputs.put_nowait("/confirm")
        await self.ui.wait("Источник mock завершён")
        matches = [value for value in self.ui.outputs if "[match]" in value]
        self.assertEqual(1, len(matches))
        self.assertIn("mock/demo-001 · filter v1", matches[0])
        self.assertIn("https://example.com/apartments/demo-001", matches[0])
        self.assertEqual(1, len(self.ui.errors))
        self.ui.inputs.put_nowait("/help")
        await self.ui.wait("Apartbot")
        self.assertFalse(self.task.done())


class RepositoryTests(unittest.TestCase):
    def test_draft_and_active_values_are_immutable_and_independent(self):
        repository = InMemoryFilterRepository()
        initial = SearchFilter(districts=FilterValue("value", ("Mitte",)))
        repository.activate(ActiveFilter(initial, 1))
        state = repository.read()
        repository.save_draft(replace(initial, districts=FilterValue("any")))
        self.assertEqual(initial, repository.read().active.filter)
        self.assertEqual(initial, state.draft)
        with self.assertRaises(FrozenInstanceError):
            state.draft.districts.value = ("Pankow",)
        exported = state.draft.to_dict()
        exported["districts"]["value"].append("Pankow")
        self.assertEqual(("Mitte",), repository.read().active.filter.districts.value)

    def test_new_repository_has_no_saved_session(self):
        first = InMemoryFilterRepository()
        first.activate(ActiveFilter(SearchFilter(), 1))
        second = InMemoryFilterRepository()
        self.assertIsNone(second.read().active)
        self.assertEqual(SearchFilter(), second.read().draft)
