package app

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/sync/errgroup"

	"apartbot/internal/adapters/telegramaccount"
	"apartbot/internal/adapters/telegrambot"
	"apartbot/internal/observability"
	"apartbot/internal/repository"
	"apartbot/internal/service"
	"apartbot/internal/websource"
)

type runner interface {
	Run(context.Context) error
}

type Application struct {
	telegram runner
	account  runner
	web      []runner
	cleaner  runner
	db       *pgxpool.Pool
}

func NewApplication(ctx context.Context, config Config) (*Application, error) {
	if err := config.validate(); err != nil {
		return nil, err
	}
	if err := config.TelegramAccount.validate(); err != nil {
		return nil, err
	}

	dbConfig, err := pgxpool.ParseConfig(strings.TrimSpace(config.DatabaseURL))
	if err != nil {
		return nil, fmt.Errorf("DATABASE_URL must be a valid PostgreSQL connection string")
	}
	dbConfig.ConnConfig.ConnectTimeout = 10 * time.Second
	if _, set := dbConfig.ConnConfig.RuntimeParams["statement_timeout"]; !set {
		dbConfig.ConnConfig.RuntimeParams["statement_timeout"] = "30s"
	}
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

	translations, err := newTranslations(config, repository.NewPostgresTranslationRepository(db))
	if err != nil {
		db.Close()
		return nil, err
	}
	if err := translations.Load(startupCtx); err != nil {
		slog.Warn("translations unavailable at startup; using built-in texts")
	}
	application, err := newApplication(config, newPostgresStores(db), rand.Reader, translations)
	if err != nil {
		db.Close()
		return nil, err
	}

	application.db = db
	application.cleaner = service.NewHistoryCleaner(repository.NewPostgresConversationRepository(db), repository.NewPostgresNotificationDelivery(db))
	return application, nil
}

// stores holds the persistence ports that the application needs.
type stores struct {
	users         service.TelegramUserStore
	filters       service.FilterStore
	conversation  service.ConversationStore
	introductions service.IntroductionStore
	sources       telegramaccount.SourceStore
	listings      service.ListingStore
	matching      service.MatchingStore
	delivery      telegrambot.NotificationStore
	acceptance    service.AcceptanceStore
	webSources    websource.Store
	usage         service.UsageStore
}

func newPostgresStores(db *pgxpool.Pool) stores {
	return stores{
		users:         repository.NewPostgresUserRepository(db),
		filters:       repository.NewPostgresFilterRepository(db),
		conversation:  repository.NewPostgresConversationRepository(db),
		introductions: repository.NewPostgresIntroductionRepository(db),
		sources:       repository.NewPostgresSourceRepository(db),
		listings:      repository.NewPostgresListingRepository(db),
		matching:      repository.NewPostgresMatchingRepository(db),
		delivery:      repository.NewPostgresNotificationDelivery(db),
		acceptance:    repository.NewPostgresAcceptanceRepository(db),
		webSources:    repository.NewPostgresWebSourceRepository(db),
		usage:         repository.NewPostgresUsageRepository(db),
	}
}

func newApplication(config Config, stores stores, random io.Reader, translations ...*service.Translations) (*Application, error) {
	if err := config.validate(); err != nil {
		return nil, err
	}
	if err := config.TelegramAccount.validate(); err != nil {
		return nil, err
	}

	return newTelegramApplication(config, stores, random, translations...)
}

func (a Application) Run(ctx context.Context) error {
	group, runCtx := errgroup.WithContext(ctx)
	clients := append([]runner{a.telegram, a.account}, a.web...)
	if a.cleaner != nil {
		clients = append(clients, a.cleaner)
	}

	for _, client := range clients {
		group.Go(func() error {
			defer observability.Recover()
			err := client.Run(runCtx)
			if err == nil && runCtx.Err() == nil {
				return fmt.Errorf("a client stopped unexpectedly")
			}
			return err
		})
	}
	if err := group.Wait(); err != nil && !errors.Is(err, ctx.Err()) {
		return err
	}
	return nil
}

func (a Application) Close() {
	if a.db != nil {
		a.db.Close()
	}
}
