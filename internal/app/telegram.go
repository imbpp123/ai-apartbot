package app

import (
	"io"
	"strings"

	"github.com/google/uuid"
	"github.com/openai/openai-go/v3"
	"github.com/openai/openai-go/v3/option"

	openaiadapter "apartbot/internal/adapters/openai"
	"apartbot/internal/adapters/telegrambot"
	"apartbot/internal/service"
)

type dialogueFactory struct {
	config       Config
	model        service.Model
	filters      service.FilterStore
	conversation service.ConversationStore
}

func (f *dialogueFactory) New(userID uuid.UUID, output service.Output) (telegrambot.Dialogue, error) {
	filters, err := service.NewFilterService(f.filters, userID)
	if err != nil {
		return nil, err
	}

	tools, err := service.NewToolOrchestration(filters, &service.PermissionGuard{}, f.config.MaxToolCalls)
	if err != nil {
		return nil, err
	}

	return service.NewDialogue(f.model, tools, f.conversation, output, f.config.MaxModelRounds)
}

func newTelegramApplication(config Config, users service.TelegramUserStore, filters service.FilterStore, conversation service.ConversationStore, random io.Reader, logs io.Writer) (*Application, error) {
	factory, err := newDialogueFactory(config, filters, conversation)
	if err != nil {
		return nil, err
	}

	runtime, err := telegrambot.New(config.TelegramToken, service.NewTelegramUserService(users, random), factory, config.MaxConcurrentTurns, config.UserQueueSize, logs)
	if err != nil {
		return nil, err
	}

	return &Application{telegram: runtime}, nil
}

func newDialogueFactory(config Config, filters service.FilterStore, conversation service.ConversationStore) (*dialogueFactory, error) {
	client := openai.NewClient(option.WithAPIKey(strings.TrimSpace(config.APIKey)), option.WithMaxRetries(config.MaxRetries), option.WithRequestTimeout(config.RequestTimeout))
	model, err := openaiadapter.NewModelClient(client, config.Model, config.MaxOutputTokens)
	if err != nil {
		return nil, err
	}

	return &dialogueFactory{config: config, model: model, filters: filters, conversation: conversation}, nil
}
