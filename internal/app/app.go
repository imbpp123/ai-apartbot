package app

import (
	"context"
	"crypto/rand"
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
	users   service.UserStore
}

func NewApplication(config Config, input io.Reader, output io.Writer) (*Application, error) {
	return newApplication(config, input, output, &repository.InMemoryUserRepository{}, rand.Reader)
}

func newApplication(config Config, input io.Reader, output io.Writer, users service.UserStore, random io.Reader) (*Application, error) {
	if err := config.validate(); err != nil {
		return nil, err
	}

	user, err := service.NewUserService(users, random).Create()
	if err != nil {
		return nil, err
	}

	client := openai.NewClient(option.WithAPIKey(strings.TrimSpace(config.APIKey)), option.WithMaxRetries(config.MaxRetries), option.WithRequestTimeout(config.RequestTimeout))
	modelClient, err := openaiadapter.NewModelClient(client, config.Model, config.MaxOutputTokens)
	if err != nil {
		return nil, err
	}

	filters, err := service.NewFilterService(&repository.InMemoryFilterRepository{}, user.ID)
	if err != nil {
		return nil, err
	}

	tools, err := service.NewToolOrchestration(filters, &service.PermissionGuard{}, config.MaxToolCalls)
	if err != nil {
		return nil, err
	}

	session, err := service.NewChatSession(modelClient, tools, &repository.InMemoryConversationRepository{}, console.NewConsoleUI(input, output), config.MaxModelRounds)
	if err != nil {
		return nil, err
	}

	return &Application{session: session, users: users}, nil
}

func (a Application) Run(ctx context.Context) error {
	return a.session.Run(ctx)
}
