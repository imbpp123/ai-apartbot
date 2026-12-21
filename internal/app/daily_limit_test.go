package app

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"

	"apartbot/internal/domain"
	"apartbot/internal/service"
)

type usageStoreStub struct {
	counters map[uuid.UUID]domain.UsageCounters
}

func (s *usageStoreStub) Reserve(_ context.Context, userID uuid.UUID, _ time.Time, limits domain.UsageLimits) (domain.UsageDecision, error) {
	if s.counters == nil {
		s.counters = map[uuid.UUID]domain.UsageCounters{}
	}

	decision, next := domain.DecideUsage(s.counters[userID], limits)
	s.counters[userID] = next
	return decision, nil
}

func (s *usageStoreStub) ReleaseNotice(_ context.Context, userID uuid.UUID, _ time.Time) error {
	counters := s.counters[userID]
	counters.Notified = false
	s.counters[userID] = counters
	return nil
}

func TestDialogueFactoryLimitsUsersButNotAdmins(t *testing.T) {
	config := testConfig(t)
	config.DailyMessageLimit = 1
	config.AdminTelegramIDs = map[string]struct{}{"7": {}}
	store := &usageStoreStub{}
	limiter, err := service.NewDailyLimiter(store, domain.UsageLimits{User: config.DailyMessageLimit, Global: config.GlobalDailyMessageLimit}, time.Now)
	if err != nil {
		t.Fatal(err)
	}

	model := &chatModelStub{}
	factory := &dialogueFactory{config: config, model: model, filters: &filterStoreStub{}, conversation: &conversationStoreStub{}, limiter: limiter}
	admin := domain.User{ID: uuid.New(), TelegramID: "7"}
	user := domain.User{ID: uuid.New(), TelegramID: "8"}
	adminOutput, userOutput := &dialogueOutputStub{}, &dialogueOutputStub{}
	adminDialogue, err := factory.New(admin, adminOutput)
	if err != nil {
		t.Fatal(err)
	}

	userDialogue, err := factory.New(user, userOutput)
	if err != nil {
		t.Fatal(err)
	}

	for range 3 {
		if err := adminDialogue.Handle(t.Context(), "hello", "en"); err != nil {
			t.Fatal(err)
		}

		if err := userDialogue.Handle(t.Context(), "hello", "en"); err != nil {
			t.Fatal(err)
		}
	}

	if _, counted := store.counters[admin.ID]; counted || len(adminOutput.texts) != 3 {
		t.Fatal("admin was counted or limited", store.counters, adminOutput.texts)
	}

	if store.counters[user.ID].UserTurns != 1 || len(userOutput.texts) != 2 || userOutput.texts[1] != service.EnglishCatalog()["userLimit"] {
		t.Fatal("user was not limited", store.counters, userOutput.texts)
	}

	if model.calls != 4 {
		t.Fatal("wrong number of model turns", model.calls)
	}
}

type chatModelStub struct{ calls int }

func (m *chatModelStub) Introduce(context.Context, string) (string, error) {
	return "Introduction", nil
}

func (m *chatModelStub) Respond(context.Context, []domain.Message, []service.ModelExchange) (service.ModelReply, error) {
	m.calls++
	return service.ModelReply{Text: "Continue"}, nil
}
