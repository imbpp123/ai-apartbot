package app

import (
	"context"
	"crypto/rand"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/openai/openai-go/v3"
	"github.com/openai/openai-go/v3/option"

	"apartbot/internal/adapters/console"
	openaiadapter "apartbot/internal/adapters/openai"
	"apartbot/internal/adapters/telegrambot"
	"apartbot/internal/domain"
	"apartbot/internal/repository"
	"apartbot/internal/service"
)

type Application struct {
	telegram *telegrambot.Runtime
	session  *service.ChatSession
	users    service.UserStore
	db       *pgxpool.Pool
}

func NewApplication(ctx context.Context, config Config, input io.Reader, output io.Writer) (*Application, error) {
	if err := config.validate(); err != nil {
		return nil, err
	}

	dbConfig, err := pgxpool.ParseConfig(strings.TrimSpace(config.DatabaseURL))
	if err != nil {
		return nil, fmt.Errorf("DATABASE_URL must be a valid PostgreSQL connection string")
	}
	dbConfig.ConnConfig.ConnectTimeout = 10 * time.Second
	startupCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	db, err := pgxpool.NewWithConfig(startupCtx, dbConfig)
	if err != nil {
		return nil, fmt.Errorf("cannot open PostgreSQL connection pool")
	}

	if err := db.Ping(startupCtx); err != nil {
		db.Close()
		return nil, fmt.Errorf("cannot connect to PostgreSQL; check DATABASE_URL and server availability")
	}

	application, err := newApplication(startupCtx, config, input, output,
		repository.NewPostgresUserRepository(db), repository.NewPostgresFilterRepository(db), repository.NewPostgresConversationRepository(db), rand.Reader)
	if err != nil {
		db.Close()
		return nil, err
	}

	application.db = db
	return application, nil
}

func newApplication(ctx context.Context, config Config, input io.Reader, output io.Writer, users service.UserStore, filterStore service.FilterStore, conversation service.ConversationStore, random io.Reader) (*Application, error) {
	if err := config.validate(); err != nil {
		return nil, err
	}

	if config.Telegram {
		return newTelegramApplication(config, users, filterStore, conversation, random, output)
	}

	userService := service.NewUserService(users, random)
	var user domain.User
	var err error
	if config.UserID == uuid.Nil {
		user, err = userService.Create(ctx)
	} else {
		user, err = userService.Get(ctx, config.UserID)
	}
	if err != nil {
		return nil, err
	}

	client := openai.NewClient(option.WithAPIKey(strings.TrimSpace(config.APIKey)), option.WithMaxRetries(config.MaxRetries), option.WithRequestTimeout(config.RequestTimeout))
	modelClient, err := openaiadapter.NewModelClient(client, config.Model, config.MaxOutputTokens)
	if err != nil {
		return nil, err
	}

	filters, err := service.NewFilterService(filterStore, user.ID)
	if err != nil {
		return nil, err
	}

	tools, err := service.NewToolOrchestration(filters, &service.PermissionGuard{}, config.MaxToolCalls)
	if err != nil {
		return nil, err
	}

	session, err := service.NewChatSession(modelClient, tools, conversation, console.NewConsoleUI(input, output), config.MaxModelRounds)
	if err != nil {
		return nil, err
	}

	return &Application{session: session, users: users}, nil
}

func (a Application) Run(ctx context.Context) error {
	if a.telegram != nil {
		return a.telegram.Run(ctx)
	}

	return a.session.Run(ctx)
}

func (a Application) Close() {
	if a.db != nil {
		a.db.Close()
	}
}
