package app

import (
	"bytes"
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"

	"apartbot/internal/domain"
	"apartbot/internal/repository"
	"apartbot/internal/service"
)

type telegramUsersStub struct {
	calls int
}

func (s *telegramUsersStub) GetByTelegramID(context.Context, string) (domain.User, error) {
	s.calls++
	return domain.User{}, domain.ErrUserNotFound
}

func (s *telegramUsersStub) RegisterTelegram(_ context.Context, user domain.User) (domain.User, error) {
	s.calls++
	return user, nil
}

func TestTelegramAssemblyDoesNotRegisterUsers(t *testing.T) {
	users := &telegramUsersStub{}
	application, err := newApplication(testConfig(t), stores{users: users, filters: &filterStoreStub{}, conversation: &conversationStoreStub{}}, bytes.NewReader(nil))
	if err != nil || application.telegram == nil || application.account == nil || users.calls != 0 {
		t.Fatal("startup registered a user before a message", application, err)
	}
	application.Close()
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

func (m *dialogueModelStub) Introduce(context.Context, string) (string, error) {
	return "Introduction", nil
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
	first, err := factory.New(domain.User{ID: firstID}, firstOutput)
	if err != nil {
		t.Fatal(err)
	}
	second, err := factory.New(domain.User{ID: secondID}, secondOutput)
	if err != nil {
		t.Fatal(err)
	}
	if err := first.Handle(t.Context(), "ready", ""); err != nil {
		t.Fatal(err)
	}
	if err := second.Handle(t.Context(), "yes", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := filters.ReadActive(t.Context(), secondID); !errors.Is(err, domain.ErrFilterNotFound) {
		t.Fatal("second user inherited permission", err)
	}
	resumed, err := factory.New(domain.User{ID: firstID}, &dialogueOutputStub{})
	if err != nil {
		t.Fatal(err)
	}
	if err := resumed.Handle(t.Context(), "yes", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := filters.ReadActive(t.Context(), firstID); !errors.Is(err, domain.ErrFilterNotFound) {
		t.Fatal("new session restored old permission", err)
	}
	if err := first.Handle(t.Context(), "yes", ""); err != nil {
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
		if _, err := factory.New(domain.User{ID: id}, &dialogueOutputStub{}); err == nil {
			t.Fatal("invalid dialogue setting accepted", stage)
		}
	}
}

type catalogAssemblyStore struct{}

func (catalogAssemblyStore) Read(context.Context, string, string) (domain.Translation, error) {
	return domain.Translation{}, nil
}

func (catalogAssemblyStore) Save(_ context.Context, row domain.Translation) (domain.Translation, error) {
	return row, nil
}

func (catalogAssemblyStore) List(context.Context, string) ([]domain.Translation, error) {
	c := service.EnglishCatalog()
	c["rooms"] = "Pièces"
	return []domain.Translation{{ID: uuid.New(), Language: "fr", Version: "v1", Texts: c}}, nil
}

type frenchAssemblyModel struct{ dialogueModelStub }

func (m *frenchAssemblyModel) Respond(context.Context, []domain.Message, []service.ModelExchange) (service.ModelReply, error) {
	m.calls++
	if m.calls > 1 {
		return service.ModelReply{Text: "Continue"}, nil
	}
	return service.ModelReply{Calls: []service.ToolCall{{ID: "prepare", Name: "prepare_activation", Arguments: []byte(`{"language":"fr"}`)}}}, nil
}

func TestDialogueFactoryUsesSharedCatalog(t *testing.T) {
	catalogs := service.NewTranslations(catalogAssemblyStore{}, nil, "v1")
	if err := catalogs.Load(t.Context()); err != nil {
		t.Fatal(err)
	}
	store := &filterStoreStub{}
	factory := &dialogueFactory{config: testConfig(t), model: &frenchAssemblyModel{}, filters: store, conversation: &conversationStoreStub{}, translations: catalogs}
	output := &dialogueOutputStub{}
	id := uuid.New()
	dialogue, err := factory.New(domain.User{ID: id}, output)
	if err != nil {
		t.Fatal(err)
	}
	if err := dialogue.Handle(t.Context(), "ready", ""); err != nil {
		t.Fatal(err)
	}
	if len(output.texts) == 0 || !strings.Contains(output.texts[0], "Pièces") {
		t.Fatal(output.texts)
	}
	if err := dialogue.Handle(t.Context(), "yes", ""); err != nil {
		t.Fatal(err)
	}
	active, err := store.ReadActive(t.Context(), id)
	if err != nil || active.NotificationLanguage != "fr" {
		t.Fatal(active, err)
	}
}

func TestWebSourcePollersFollowConfig(t *testing.T) {
	for _, tc := range []struct {
		stadtUndLand, covivio, vonovia, deutscheWohnen, inBerlinWohnen, gewobag bool
		want                                                                    int
	}{
		{true, true, true, true, true, true, 6},
		{true, false, true, true, true, false, 4},
		{false, true, false, true, false, false, 2},
		{true, true, true, false, true, false, 4},
		{false, false, false, false, false, true, 1},
		{false, false, false, false, false, false, 0},
	} {
		config := testConfig(t)
		config.StadtUndLand = tc.stadtUndLand
		config.Covivio = tc.covivio
		config.Vonovia = tc.vonovia
		config.DeutscheWohnen = tc.deutscheWohnen
		config.InBerlinWohnen = tc.inBerlinWohnen
		config.Gewobag = tc.gewobag
		application, err := newApplication(config, stores{users: &telegramUsersStub{}, filters: &filterStoreStub{}, conversation: &conversationStoreStub{},
			webSources: repository.NewPostgresWebSourceRepository(nil)}, bytes.NewReader(nil))
		if err != nil {
			t.Fatal(err)
		}

		if len(application.web) != tc.want {
			t.Fatalf("%+v: %d pollers", tc, len(application.web))
		}
	}

	config := testConfig(t)
	config.Vonovia = false
	var keys []string
	for _, source := range enabledWebSources(config) {
		keys = append(keys, source.key)
	}

	if slices.Contains(keys, "vonovia") || !slices.Contains(keys, "deutschewohnen") {
		t.Fatal("VONOVIA_ENABLED=false must stop only Vonovia", keys)
	}
}

// Each source that needs permission starts only with its own setting.
func TestSourcesThatNeedPermission(t *testing.T) {
	names := []string{"howoge", "berlinovo", "degewo", "gesobau", "wbm"}
	for _, enabled := range append([]string{""}, names...) {
		env := map[string]string{"TELEGRAM_API_ID": "123", "TELEGRAM_API_HASH": "hash", "TELEGRAM_BOT_TOKEN": "test-token", "OPENAI_API_KEY": "test-key",
			"OPENAI_MODEL": "test-model", "DATABASE_URL": "postgresql://user:password@localhost/test"}
		if enabled != "" {
			env[strings.ToUpper(enabled)+"_ENABLED"] = "true"
		}

		config, err := LoadConfig(func(key string) string { return env[key] })
		if err != nil {
			t.Fatal(err)
		}

		sources := enabledWebSources(config)
		for _, name := range names {
			found := slices.ContainsFunc(sources, func(source webSource) bool { return source.key == name })
			if found != (name == enabled) {
				t.Errorf("setting for %q: %s poller %v", enabled, name, found)
			}
		}
	}
}

func TestWebSourceList(t *testing.T) {
	seen := map[string]bool{}
	for _, source := range webSources(testConfig(t)) {
		if source.key == "" || seen[source.key] || source.fetcher == nil || source.parser == nil || domain.SourceName(source.key) == "" {
			t.Fatalf("bad web source %+v", source)
		}

		seen[source.key] = true
	}
}

func (*telegramUsersStub) UnblockTelegram(context.Context, string) error {
	return nil
}
