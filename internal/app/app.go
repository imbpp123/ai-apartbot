package app

import (
	"context"
	"io"
	"strings"

	"github.com/openai/openai-go/v3"
	"github.com/openai/openai-go/v3/option"

	"apartbot/internal/adapters/console"
	openaiadapter "apartbot/internal/adapters/openai"
	"apartbot/internal/repository"
	"apartbot/internal/service"
)

type Application struct {
	session *service.ChatSession
}

func NewApplication(config Config, input io.Reader, output io.Writer) (*Application, error) {
	if err := config.validate(); err != nil {
		return nil, err
	}

	client := openai.NewClient(option.WithAPIKey(strings.TrimSpace(config.APIKey)), option.WithMaxRetries(config.MaxRetries), option.WithRequestTimeout(config.RequestTimeout))
	modelClient, err := openaiadapter.NewModelClient(client, config.Model, openaiadapter.PromptLoader{}, config.MaxOutputTokens)
	if err != nil {
		return nil, err
	}

	tools, err := service.NewToolOrchestration(service.NewFilterService(&repository.FilterRepository{}), &service.PermissionGuard{}, config.MaxToolCalls)
	if err != nil {
		return nil, err
	}

	session, err := service.NewChatSession(modelClient, tools, &repository.ConversationRepository{}, console.NewConsoleUI(input, output), config.MaxModelRounds)
	if err != nil {
		return nil, err
	}

	return &Application{session: session}, nil
}

func (a Application) Run(ctx context.Context) error {
	return a.session.Run(ctx)
}
