package service

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"apartbot/internal/domain"
)

// usageStoreStub keeps the counters of one user in memory.
type usageStoreStub struct {
	counters map[string]domain.UsageCounters
	days     []string
	err      error
	// releaseErr is returned by ReleaseNotice.
	releaseErr error
	// onReserve runs after each successful reserve.
	onReserve func()
}

func (s *usageStoreStub) Reserve(_ context.Context, _ uuid.UUID, day time.Time, limits domain.UsageLimits) (domain.UsageDecision, error) {
	if s.err != nil {
		return domain.UsageDecision{}, s.err
	}

	if s.counters == nil {
		s.counters = map[string]domain.UsageCounters{}
	}

	key := day.Format(time.DateOnly)
	s.days = append(s.days, key)
	decision, next := domain.DecideUsage(s.counters[key], limits)
	s.counters[key] = next
	if s.onReserve != nil {
		s.onReserve()
	}

	return decision, nil
}

func (s *usageStoreStub) ReleaseNotice(ctx context.Context, _ uuid.UUID, day time.Time) error {
	if err := ctx.Err(); err != nil {
		return err
	}

	if s.releaseErr != nil {
		return s.releaseErr
	}

	key := day.Format(time.DateOnly)
	counters := s.counters[key]
	counters.Notified = false
	s.counters[key] = counters
	return nil
}

func (s *usageStoreStub) turns() int {
	total := 0
	for _, counters := range s.counters {
		total += counters.UserTurns
	}

	return total
}

func fixedClock(value time.Time) func() time.Time {
	return func() time.Time { return value }
}

func limitedSession(t *testing.T, model *scriptedModel, store *usageStoreStub, limits domain.UsageLimits, catalogs CatalogSource) (*ChatSession, *conversationStoreStub, *replyRecorder) {
	t.Helper()
	_, _, tools := newTools(t, 6)
	history := &conversationStoreStub{}
	ui := &replyRecorder{}
	session, err := NewDialogue(model, tools, history, ui, 8)
	if err != nil {
		t.Fatal(err)
	}

	limiter, err := NewDailyLimiter(store, limits, fixedClock(time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)))
	if err != nil {
		t.Fatal(err)
	}

	session.Limit(limiter, catalogs)
	return session, history, ui
}

func TestDailyLimitRefusesWithOneNoticeThenSilence(t *testing.T) {
	model := &scriptedModel{}
	store := &usageStoreStub{}
	session, history, ui := limitedSession(t, model, store, domain.UsageLimits{User: 2, Global: 100}, nil)
	for _, text := range []string{"one", "two", "three", "four"} {
		if err := session.Handle(t.Context(), text, "en"); err != nil {
			t.Fatal(err)
		}
	}

	if model.calls != 2 || store.turns() != 2 {
		t.Fatalf("model calls %d, counted %d", model.calls, store.turns())
	}

	notices := 0
	for _, text := range ui.output {
		if text == EnglishCatalog()["userLimit"] {
			notices++
		}
	}

	if notices != 1 || len(ui.output) != 3 {
		t.Fatal("want two answers and one notice", ui.output)
	}

	for _, message := range readHistory(t, history, testUserID) {
		if message.Content == "three" || message.Content == "four" || message.Content == EnglishCatalog()["userLimit"] {
			t.Fatal("refused message or notice was stored", message)
		}
	}
}

func TestDailyLimitRetriesNoticeAfterFailedSend(t *testing.T) {
	model := &scriptedModel{}
	store := &usageStoreStub{counters: map[string]domain.UsageCounters{"2026-12-21": {UserTurns: 2}}}
	session, _, ui := limitedSession(t, model, store, domain.UsageLimits{User: 2, Global: 100}, nil)
	ui.writeError = true
	if err := session.Handle(t.Context(), "three", "en"); err == nil {
		t.Fatal("failed notice send was not reported")
	}

	if store.counters["2026-12-21"].Notified {
		t.Fatal("notice stays marked as sent after a failed send")
	}

	ui.writeError = false
	for _, text := range []string{"four", "five"} {
		if err := session.Handle(t.Context(), text, "en"); err != nil {
			t.Fatal(err)
		}
	}

	if model.calls != 0 || len(ui.output) != 1 || ui.output[0] != EnglishCatalog()["userLimit"] {
		t.Fatal("want one notice after the failed send", ui.output)
	}
}

func TestDailyLimitReleasesNoticeWhenContextIsCanceled(t *testing.T) {
	model := &scriptedModel{}
	store := &usageStoreStub{counters: map[string]domain.UsageCounters{"2026-12-21": {UserTurns: 2}}}
	session, _, ui := limitedSession(t, model, store, domain.UsageLimits{User: 2, Global: 100}, nil)
	ui.cancelOnWrite = true
	ctx, cancel := context.WithCancel(t.Context())
	ui.cancel = cancel
	if err := session.Handle(ctx, "three", "en"); err == nil {
		t.Fatal("canceled notice send was not reported")
	}

	if store.counters["2026-12-21"].Notified {
		t.Fatal("notice stays marked as sent after a canceled send")
	}
}

func TestDailyLimitReportsReleaseError(t *testing.T) {
	model := &scriptedModel{}
	store := &usageStoreStub{counters: map[string]domain.UsageCounters{"2026-12-21": {UserTurns: 2}}, releaseErr: errors.New("release failed")}
	session, _, ui := limitedSession(t, model, store, domain.UsageLimits{User: 2, Global: 100}, nil)
	ui.writeError = true
	err := session.Handle(t.Context(), "three", "en")
	if err == nil || !strings.Contains(err.Error(), "write failed") || !strings.Contains(err.Error(), "release failed") {
		t.Fatal("want both send and release errors", err)
	}
}

func TestDailyLimitGlobalNotice(t *testing.T) {
	model := &scriptedModel{}
	store := &usageStoreStub{counters: map[string]domain.UsageCounters{"2026-12-21": {GlobalTurns: 5}}}
	session, _, ui := limitedSession(t, model, store, domain.UsageLimits{User: 2, Global: 5}, nil)
	for _, text := range []string{"one", "two"} {
		if err := session.Handle(t.Context(), text, "en"); err != nil {
			t.Fatal(err)
		}
	}

	if model.calls != 0 || len(ui.output) != 1 || ui.output[0] != EnglishCatalog()["globalLimit"] {
		t.Fatal("global limit did not refuse with one notice", ui.output)
	}
}

func TestDailyLimitDoesNotCountCommandsEmptyTextOrConfirmation(t *testing.T) {
	model := &scriptedModel{replies: []ModelReply{toolReply("1", "save_filter", `{"rooms":{"min":2}}`), toolReply("2", "prepare_activation", `{"language":"en"}`), {Text: "hidden"}}}
	store := &usageStoreStub{}
	session, _, ui := limitedSession(t, model, store, domain.UsageLimits{User: 1, Global: 100}, nil)
	for _, text := range []string{"/start", "/help", "  ", "two rooms, ready", "yes"} {
		if err := session.Handle(t.Context(), text, "en"); err != nil {
			t.Fatal(err)
		}
	}

	if store.turns() != 1 || len(store.days) != 1 || !ui.contains("Filter activated.") {
		t.Fatal("only the model message must count", store.days, ui.output)
	}
}

func TestDailyLimitCountsBeforeModelAndKeepsCountWhenModelFails(t *testing.T) {
	model := &scriptedModel{failAt: 1}
	store := &usageStoreStub{}
	session, _, ui := limitedSession(t, model, store, domain.UsageLimits{User: 1, Global: 100}, nil)
	store.onReserve = func() {
		if model.calls != 0 {
			t.Error("model was called before the message was counted")
		}
	}

	if err := session.Handle(t.Context(), "hello", "en"); err != nil || !ui.contains(unavailableText) {
		t.Fatal(err, ui.output)
	}

	store.onReserve = nil
	if err := session.Handle(t.Context(), "again", "en"); err != nil || model.calls != 1 || !ui.contains(EnglishCatalog()["userLimit"]) {
		t.Fatal("failed model turn was not counted", err, ui.output)
	}
}

func TestDailyLimitStoreErrorStopsModel(t *testing.T) {
	model := &scriptedModel{}
	want := errors.New("database unavailable")
	session, history, _ := limitedSession(t, model, &usageStoreStub{err: want}, domain.UsageLimits{User: 1, Global: 1}, nil)
	if err := session.Handle(t.Context(), "hello", "en"); !errors.Is(err, want) || model.calls != 0 {
		t.Fatal("store error was lost or model called", err)
	}

	if len(readHistory(t, history, testUserID)) != 0 {
		t.Fatal("message stored after store error")
	}
}

func TestDailyLimitHidesConfirmationPromptAfterRefusal(t *testing.T) {
	model := &scriptedModel{replies: []ModelReply{toolReply("1", "save_filter", `{"rooms":{"min":2}}`), toolReply("2", "prepare_activation", `{"language":"en"}`), {Text: "hidden"}}}
	store := &usageStoreStub{}
	session, _, ui := limitedSession(t, model, store, domain.UsageLimits{User: 1, Global: 100}, nil)
	if err := session.Handle(t.Context(), "two rooms, ready", "en"); err != nil {
		t.Fatal(err)
	}

	if prompt, err := session.ConfirmationPrompt(t.Context()); err != nil || prompt == "" {
		t.Fatal("confirmation prompt missing before refusal", prompt, err)
	}

	for range 2 {
		if err := session.Handle(t.Context(), "change the price", "en"); err != nil {
			t.Fatal(err)
		}

		if prompt, err := session.ConfirmationPrompt(t.Context()); err != nil || prompt != "" {
			t.Fatal("confirmation prompt after refusal", prompt, err)
		}
	}

	if err := session.Handle(t.Context(), "yes", "en"); err != nil || !ui.contains("Filter activated.") {
		t.Fatal("confirmation after a refusal failed", err, ui.output)
	}
}

func TestNilLimiterNeverLimits(t *testing.T) {
	model := &scriptedModel{}
	_, _, tools := newTools(t, 6)
	session, err := NewDialogue(model, tools, &conversationStoreStub{}, &replyRecorder{}, 8)
	if err != nil {
		t.Fatal(err)
	}

	for range 30 {
		if err := session.Handle(t.Context(), "hello", "en"); err != nil {
			t.Fatal(err)
		}
	}

	if model.calls != 30 {
		t.Fatal("session without limiter was limited", model.calls)
	}
}

func TestDailyLimitNoticeLanguage(t *testing.T) {
	failing := translationGeneratorFunc(func(context.Context, string) (map[string]string, error) {
		return nil, errors.New("OpenAI failed")
	})
	french := translationGeneratorFunc(func(context.Context, string) (map[string]string, error) {
		c := EnglishCatalog()
		c["userLimit"] = "Limite atteinte."
		return c, nil
	})
	ru, _ := limitTexts("ru")
	de, _ := limitTexts("de")
	en, _ := limitTexts("en")
	for _, tc := range []struct {
		language  string
		generator TranslationGenerator
		want      string
	}{
		{"ru", failing, ru},
		{"DE", failing, de},
		{"", failing, en},
		{"not a language!", failing, en},
		{"fr", failing, en},
		{"fr", french, "Limite atteinte."},
	} {
		t.Run(tc.language, func(t *testing.T) {
			catalogs := NewTranslations(&translationMemoryStore{}, tc.generator, "v1")
			session, _, ui := limitedSession(t, &scriptedModel{}, &usageStoreStub{counters: map[string]domain.UsageCounters{"2026-12-21": {UserTurns: 1}}}, domain.UsageLimits{User: 1, Global: 100}, catalogs)
			if err := session.Handle(t.Context(), "hello", tc.language); err != nil {
				t.Fatal(err)
			}

			if len(ui.output) != 1 || ui.output[0] != tc.want {
				t.Fatalf("got %q, want %q", ui.output, tc.want)
			}
		})
	}
}

func TestDailyLimiterUsesBerlinCalendarDay(t *testing.T) {
	for _, tc := range []struct {
		name string
		now  time.Time
		want string
	}{
		{"winter before midnight", time.Date(2026, 12, 21, 22, 59, 59, 0, time.UTC), "2026-12-21"},
		{"winter midnight", time.Date(2026, 12, 21, 23, 0, 0, 0, time.UTC), "2026-12-22"},
		{"before spring change day", time.Date(2026, 3, 28, 22, 59, 59, 0, time.UTC), "2026-03-28"},
		{"spring change day starts", time.Date(2026, 3, 28, 23, 0, 0, 0, time.UTC), "2026-03-29"},
		{"spring change day ends", time.Date(2026, 3, 29, 21, 59, 59, 0, time.UTC), "2026-03-29"},
		{"after spring change day", time.Date(2026, 3, 29, 22, 0, 0, 0, time.UTC), "2026-03-30"},
		{"before autumn change day", time.Date(2026, 10, 24, 21, 59, 59, 0, time.UTC), "2026-10-24"},
		{"autumn change day starts", time.Date(2026, 10, 24, 22, 0, 0, 0, time.UTC), "2026-10-25"},
		{"autumn change day ends", time.Date(2026, 10, 25, 22, 59, 59, 0, time.UTC), "2026-10-25"},
		{"after autumn change day", time.Date(2026, 10, 25, 23, 0, 0, 0, time.UTC), "2026-10-26"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			store := &usageStoreStub{}
			limiter, err := NewDailyLimiter(store, domain.UsageLimits{User: 1, Global: 1}, fixedClock(tc.now))
			if err != nil {
				t.Fatal(err)
			}

			if _, err := limiter.Check(t.Context(), testUserID); err != nil || len(store.days) != 1 || store.days[0] != tc.want {
				t.Fatalf("got %v, want %s, %v", store.days, tc.want, err)
			}
		})
	}
}

func TestDailyLimiterLogsOncePerUserAndDay(t *testing.T) {
	var output bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&output, nil)))
	t.Cleanup(func() { slog.SetDefault(previous) })
	store := &usageStoreStub{}
	limiter, err := NewDailyLimiter(store, domain.UsageLimits{User: 1, Global: 100}, fixedClock(time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)))
	if err != nil {
		t.Fatal(err)
	}

	for range 3 {
		if _, err := limiter.Check(t.Context(), testUserID); err != nil {
			t.Fatal(err)
		}
	}

	if strings.Count(output.String(), "daily message limit reached") != 1 || !strings.Contains(output.String(), "level=WARN") || !strings.Contains(output.String(), testUserID.String()) {
		t.Fatal("user limit log is wrong", output.String())
	}

	output.Reset()
	store.counters = map[string]domain.UsageCounters{"2026-12-21": {GlobalTurns: 100}}
	for range 2 {
		if _, err := limiter.Check(t.Context(), uuid.New()); err != nil {
			t.Fatal(err)
		}
	}

	if strings.Count(output.String(), "global daily message limit reached") != 1 || !strings.Contains(output.String(), "level=ERROR") || strings.Contains(output.String(), "user_id") {
		t.Fatal("global limit log is wrong", output.String())
	}
}

func TestNewDailyLimiterValidates(t *testing.T) {
	clock := fixedClock(time.Now())
	for _, tc := range []struct {
		store  UsageStore
		limits domain.UsageLimits
		now    func() time.Time
	}{
		{nil, domain.UsageLimits{User: 1, Global: 1}, clock},
		{&usageStoreStub{}, domain.UsageLimits{User: 1, Global: 1}, nil},
		{&usageStoreStub{}, domain.UsageLimits{User: 0, Global: 1}, clock},
		{&usageStoreStub{}, domain.UsageLimits{User: 1, Global: 0}, clock},
	} {
		if _, err := NewDailyLimiter(tc.store, tc.limits, tc.now); err == nil {
			t.Fatal("invalid limiter accepted", tc)
		}
	}
}
