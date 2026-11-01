package app

import (
	"context"
	"crypto/rand"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"apartbot/internal/adapters/telegrambot"
	"apartbot/internal/repository"
	"apartbot/internal/service"
)

type Application struct {
	telegram *telegrambot.Runtime
	db       *pgxpool.Pool
}

func NewApplication(ctx context.Context, config Config) (*Application, error) {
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

	application, err := newApplication(config,
		repository.NewPostgresUserRepository(db), repository.NewPostgresFilterRepository(db), repository.NewPostgresConversationRepository(db), repository.NewPostgresIntroductionRepository(db), rand.Reader)
	if err != nil {
		db.Close()
		return nil, err
	}

	application.db = db
	return application, nil
}

func newApplication(config Config, users service.TelegramUserStore, filters service.FilterStore, conversation service.ConversationStore, introductions service.IntroductionStore, random io.Reader) (*Application, error) {
	if err := config.validate(); err != nil {
		return nil, err
	}

	return newTelegramApplication(config, users, filters, conversation, introductions, random)
}

func (a Application) Run(ctx context.Context) error {
	return a.telegram.Run(ctx)
}

func (a Application) Close() {
	if a.db != nil {
		a.db.Close()
	}
}
