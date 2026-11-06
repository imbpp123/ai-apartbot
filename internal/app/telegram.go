package app

import (
	"context"
	"errors"
	"io"
	"strings"

	"github.com/google/uuid"
	"github.com/openai/openai-go/v3"
	"github.com/openai/openai-go/v3/option"

	"apartbot/internal/adapters/berlinflats"
	openaiadapter "apartbot/internal/adapters/openai"
	"apartbot/internal/adapters/telegramaccount"
	"apartbot/internal/adapters/telegrambot"
	"apartbot/internal/service"
)

type dialogueFactory struct {
	translations *service.Translations
	config       Config
	model        service.Model
	filters      service.FilterStore
	conversation service.ConversationStore
}

func (f *dialogueFactory) New(userID uuid.UUID, output service.Output) (telegrambot.Dialogue, error) {
	filters, err := service.NewFilterService(f.filters, userID, f.translations)
	if err != nil {
		return nil, err
	}

	tools, err := service.NewToolOrchestration(filters, &service.PermissionGuard{}, f.config.MaxToolCalls)
	if err != nil {
		return nil, err
	}

	return service.NewDialogue(f.model, tools, f.conversation, output, f.config.MaxModelRounds)
}

func newTelegramApplication(config Config, users service.TelegramUserStore, filters service.FilterStore, conversation service.ConversationStore, introductions service.IntroductionStore, sources telegramaccount.SourceStore, listings service.ListingStore, matching service.MatchingStore, delivery telegrambot.NotificationStore, acceptance service.AcceptanceStore, random io.Reader, translations ...*service.Translations) (*Application, error) {
	factory, err := newDialogueFactory(config, filters, conversation, introductions)
	if err != nil {
		return nil, err
	}

	if len(translations) > 0 {
		factory.translations = translations[0]
	}
	runtime, err := telegrambot.New(config.TelegramToken, service.NewTelegramUserService(users, random), factory, config.MaxConcurrentTurns, config.UserQueueSize)
	if err != nil {
		return nil, err
	}

	if delivery != nil {
		runtime.ConfigureNotifications(delivery, random, translations...)
	}
	processor := service.NewListingProcessor(listings, map[string]service.ListingParser{"berlinflatsbot": berlinflats.Parser{}}, random)
	account := telegramaccount.New(config.TelegramAccount.APIID, config.TelegramAccount.APIHash, config.TelegramAccount.SessionPath, strings.Split(config.TelegramAccount.SourceChats, ","), sources, sourcePipeline{processor, service.NewMatchingProcessor(matching, random, translations...), service.NewAcceptanceProcessor(acceptance, berlinflats.Parser{}, random)})
	account.ConfigureAcceptance(config.TelegramAccount.AcceptanceChat)
	return &Application{telegram: runtime, account: account}, nil
}

func newDialogueFactory(config Config, filters service.FilterStore, conversation service.ConversationStore, introductions service.IntroductionStore) (*dialogueFactory, error) {
	client := openai.NewClient(option.WithAPIKey(strings.TrimSpace(config.APIKey)), option.WithMaxRetries(config.MaxRetries), option.WithRequestTimeout(config.RequestTimeout))
	model, err := openaiadapter.NewModelClient(client, config.Model, config.MaxOutputTokens)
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
	client := openai.NewClient(option.WithAPIKey(strings.TrimSpace(config.APIKey)), option.WithMaxRetries(config.MaxRetries), option.WithRequestTimeout(config.RequestTimeout))
	model, err := openaiadapter.NewModelClient(client, config.Model, config.MaxOutputTokens)
	if err != nil {
		return nil, err
	}
	return service.NewTranslations(store, model, openaiadapter.TranslationVersion()), nil
}
