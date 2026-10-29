package app

import (
	"bytes"
	"context"
	"errors"
	"io"
	"strings"
	"testing"

	"github.com/google/uuid"

	"apartbot/internal/domain"
	"apartbot/internal/service"
)

type telegramUsersStub struct {
	userStoreStub
}

func (s *telegramUsersStub) GetByTelegramID(context.Context, string) (domain.User, error) {
	return domain.User{}, domain.ErrUserNotFound
}

func (s *telegramUsersStub) RegisterTelegram(_ context.Context, user domain.User) (domain.User, error) {
	return user, nil
}

func TestTelegramAssemblyDoesNotCreateConsoleUser(t *testing.T) {
	config := testConfig(t)
	config.Telegram = true
	config.TelegramToken = "123:test-token"
	users := &telegramUsersStub{}
	application, err := newApplication(t.Context(), config, strings.NewReader(""), io.Discard, users, &filterStoreStub{}, &conversationStoreStub{}, bytes.NewReader(nil))
	if err != nil || application.telegram == nil || application.session != nil || len(users.users) != 0 {
		t.Fatal("Telegram assembly created a console user or session", application, err)
	}
	application.Close()

	if _, err := newApplication(t.Context(), config, strings.NewReader(""), io.Discard, &userStoreStub{}, &filterStoreStub{}, &conversationStoreStub{}, bytes.NewReader(nil)); err == nil {
		t.Fatal("storage without Telegram lookup was accepted")
	}
	config.UserID = uuid.New()
	if _, err := NewApplication(t.Context(), config, strings.NewReader(""), io.Discard); err == nil || !strings.Contains(err.Error(), "--user-id") {
		t.Fatal("Telegram accepted a console user flag", err)
	}
}

type dialogueOutputStub struct {
	texts []string
}

func (o *dialogueOutputStub) Write(_ context.Context, text string) error {
	o.texts = append(o.texts, text)
	return nil
}

type dialogueModelStub struct {
	calls int
}

func (m *dialogueModelStub) Respond(context.Context, []domain.Message, []service.ModelExchange) (service.ModelReply, error) {
	m.calls++
	if m.calls == 1 {
		return service.ModelReply{Calls: []service.ToolCall{{ID: "prepare", Name: "prepare_activation", Arguments: []byte(`{"language":"en"}`)}}}, nil
	}

	return service.ModelReply{Text: "Continue"}, nil
}

func TestDialogueFactoryIsolatesUsersAndFreshPermission(t *testing.T) {
	filters := &filterStoreStub{}
	model := &dialogueModelStub{}
	factory := &dialogueFactory{config: testConfig(t), model: model, filters: filters, conversation: &conversationStoreStub{}}
	firstID, secondID := uuid.New(), uuid.New()
	firstOutput, secondOutput := &dialogueOutputStub{}, &dialogueOutputStub{}
	first, err := factory.New(firstID, firstOutput)
	if err != nil {
		t.Fatal(err)
	}
	second, err := factory.New(secondID, secondOutput)
	if err != nil {
		t.Fatal(err)
	}
	if err := first.Handle(t.Context(), "ready"); err != nil {
		t.Fatal(err)
	}
	if err := second.Handle(t.Context(), "yes"); err != nil {
		t.Fatal(err)
	}
	if _, err := filters.ReadActive(t.Context(), secondID); !errors.Is(err, domain.ErrFilterNotFound) {
		t.Fatal("second user inherited permission", err)
	}
	resumed, err := factory.New(firstID, &dialogueOutputStub{})
	if err != nil {
		t.Fatal(err)
	}
	if err := resumed.Handle(t.Context(), "yes"); err != nil {
		t.Fatal(err)
	}
	if _, err := filters.ReadActive(t.Context(), firstID); !errors.Is(err, domain.ErrFilterNotFound) {
		t.Fatal("new session restored old permission", err)
	}
	if err := first.Handle(t.Context(), "yes"); err != nil {
		t.Fatal(err)
	}
	if _, err := filters.ReadActive(t.Context(), firstID); err != nil {
		t.Fatal("owner could not use their permission", err)
	}
	if len(firstOutput.texts) != 2 || len(secondOutput.texts) != 1 || secondOutput.texts[0] != "Continue" {
		t.Fatal("user replies were mixed", firstOutput.texts, secondOutput.texts)
	}
}

func TestDialogueFactoryRejectsInvalidInputs(t *testing.T) {
	for _, stage := range []string{"user", "calls", "rounds"} {
		factory := &dialogueFactory{config: testConfig(t), filters: &filterStoreStub{}, conversation: &conversationStoreStub{}}
		id := uuid.New()
		switch stage {
		case "user":
			id = uuid.Nil
		case "calls":
			factory.config.MaxToolCalls = 0
		case "rounds":
			factory.config.MaxModelRounds = 0
		}
		if _, err := factory.New(id, &dialogueOutputStub{}); err == nil {
			t.Fatal("invalid dialogue setting accepted", stage)
		}
	}
}
