package app

import (
	"context"
	"errors"
	"github.com/openai/openai-go/v3"
	"github.com/openai/openai-go/v3/option"
	"io"
	"strings"
	"time"

	"apartbot/internal/adapters/berlinflats"
	openaiadapter "apartbot/internal/adapters/openai"
	"apartbot/internal/adapters/telegramaccount"
	"apartbot/internal/adapters/telegrambot"
	"apartbot/internal/domain"
	"apartbot/internal/service"
	"apartbot/internal/websource"
)

type dialogueFactory struct {
	translations *service.Translations
	config       Config
	model        service.Model
	filters      service.FilterStore
	conversation service.ConversationStore
	limiter      *service.DailyLimiter
}

func (f *dialogueFactory) New(user domain.User, output service.Output) (telegrambot.Dialogue, error) {
	filters, err := service.NewFilterService(f.filters, user.ID, f.translations)
	if err != nil {
		return nil, err
	}

	tools, err := service.NewToolOrchestration(filters, &service.PermissionGuard{}, f.config.MaxToolCalls)
	if err != nil {
		return nil, err
	}

	dialogue, err := service.NewDialogue(f.model, tools, f.conversation, output, f.config.MaxModelRounds)
	if err != nil {
		return nil, err
	}

	// Admins are never limited and never counted.
	if _, admin := f.config.AdminTelegramIDs[user.TelegramID]; f.limiter != nil && !admin {
		var catalogs service.CatalogSource
		if f.translations != nil {
			catalogs = f.translations
		}

		dialogue.Limit(f.limiter, catalogs)
	}

	return dialogue, nil
}

func newTelegramApplication(config Config, stores stores, random io.Reader, translations ...*service.Translations) (*Application, error) {
	factory, err := newDialogueFactory(config, stores.filters, stores.conversation, stores.introductions)
	if err != nil {
		return nil, err
	}

	if len(translations) > 0 {
		factory.translations = translations[0]
	}

	if stores.usage != nil {
		limits := domain.UsageLimits{User: config.DailyMessageLimit, Global: config.GlobalDailyMessageLimit}
		factory.limiter, err = service.NewDailyLimiter(stores.usage, limits, time.Now)
		if err != nil {
			return nil, err
		}
	}

	users := service.NewTelegramUserService(stores.users, random)
	runtime, err := telegrambot.New(config.TelegramToken, users, factory, config.MaxConcurrentTurns, config.UserQueueSize)
	if err != nil {
		return nil, err
	}

	if stores.delivery != nil {
		runtime.ConfigureNotifications(stores.delivery, random, translations...)
	}

	parsers := map[string]service.ListingParser{"berlinflatsbot": berlinflats.Parser{}}
	sources := enabledWebSources(config)
	for _, source := range sources {
		parsers[source.key] = source.parser
	}

	pipeline := sourcePipeline{
		listings:   service.NewListingProcessor(stores.listings, parsers, random),
		matching:   service.NewMatchingProcessor(stores.matching, random, translations...),
		acceptance: service.NewAcceptanceProcessor(stores.acceptance, berlinflats.Parser{}, random),
	}
	account := telegramaccount.New(
		config.TelegramAccount.APIID,
		config.TelegramAccount.APIHash,
		config.TelegramAccount.SessionPath,
		strings.Split(config.TelegramAccount.SourceChats, ","),
		stores.sources,
		pipeline,
	)
	account.ConfigureAcceptance(config.TelegramAccount.AcceptanceChat)

	application := &Application{telegram: runtime, account: account}
	if stores.webSources != nil {
		for _, source := range sources {
			application.web = append(application.web, websource.NewPoller(source.key, source.fetcher, stores.webSources, pipeline))
		}
	}

	return application, nil
}

func newDialogueFactory(config Config, filters service.FilterStore, conversation service.ConversationStore, introductions service.IntroductionStore) (*dialogueFactory, error) {
	model, err := newModelClient(config)
	if err != nil {
		return nil, err
	}

	return &dialogueFactory{config: config, model: service.NewCachedModel(model, introductions, openaiadapter.IntroductionVersion()), filters: filters, conversation: conversation}, nil
}

type sourcePipeline struct {
	listings   *service.ListingProcessor
	matching   *service.MatchingProcessor
	acceptance *service.AcceptanceProcessor
}

func (p sourcePipeline) Process(ctx context.Context, name string, accountID int64, source string) error {
	if name == telegramaccount.AcceptanceSourceName {
		return p.acceptance.Process(ctx, accountID, source)
	}
	parseErr := p.listings.Process(ctx, name, accountID, source)
	matchErr := p.matching.Process(ctx, accountID, source)
	return errors.Join(parseErr, matchErr)
}

func newTranslations(config Config, store service.TranslationStore) (*service.Translations, error) {
	model, err := newModelClient(config)
	if err != nil {
		return nil, err
	}

	return service.NewTranslations(store, model, openaiadapter.TranslationVersion()), nil
}

func newModelClient(config Config) (*openaiadapter.ModelClient, error) {
	client := openai.NewClient(
		option.WithAPIKey(strings.TrimSpace(config.APIKey)),
		option.WithMaxRetries(config.MaxRetries),
		option.WithRequestTimeout(config.RequestTimeout),
	)

	return openaiadapter.NewModelClient(client, config.Model, config.MaxOutputTokens)
}
