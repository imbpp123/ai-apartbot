package service

import (
	"context"
	"errors"
	"maps"
	"strings"
	"sync"
	"testing"

	"apartbot/internal/domain"
)

type translationMemoryStore struct {
	mu   sync.Mutex
	rows map[string]domain.Translation
	fail bool
}

func (s *translationMemoryStore) Read(_ context.Context, language, version string) (domain.Translation, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.fail {
		return domain.Translation{}, errors.New("store unavailable")
	}
	return s.rows[language+version], nil
}

func (s *translationMemoryStore) List(_ context.Context, version string) ([]domain.Translation, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.fail {
		return nil, errors.New("store unavailable")
	}
	var rows []domain.Translation
	for _, row := range s.rows {
		if row.Version == version {
			rows = append(rows, row)
		}
	}
	return rows, nil
}

func (s *translationMemoryStore) Save(_ context.Context, row domain.Translation) (domain.Translation, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.fail {
		return domain.Translation{}, errors.New("store unavailable")
	}
	if s.rows == nil {
		s.rows = make(map[string]domain.Translation)
	}
	if old, ok := s.rows[row.Language+row.Version]; ok {
		return old, nil
	}
	row.Texts = maps.Clone(row.Texts)
	s.rows[row.Language+row.Version] = row
	return row, nil
}

type translationGeneratorFunc func(context.Context, string) (map[string]string, error)

func (f translationGeneratorFunc) Generate(ctx context.Context, language string) (map[string]string, error) {
	return f(ctx, language)
}

func TestTranslationsReuseReloadAndVersion(t *testing.T) {
	store := &translationMemoryStore{}
	calls := 0
	generator := translationGeneratorFunc(func(context.Context, string) (map[string]string, error) {
		calls++
		c := EnglishCatalog()
		c["nSource"] = "Origine"
		c["openListing"] = "Voir l'annonce"
		return c, nil
	})
	cache := NewTranslations(store, generator, "v1")
	for range 2 {
		c, err := cache.Ensure(t.Context(), " FR ")
		if err != nil || c["nSource"] != "Origine" {
			t.Fatal(c, err)
		}
		c["nSource"] = "changed"
	}
	fresh := NewTranslations(store, generator, "v1")
	if err := fresh.Load(t.Context()); err != nil {
		t.Fatal(err)
	}
	if fresh.Lookup("fr")["nSource"] != "Origine" || calls != 1 {
		t.Fatal("catalog was not reused", calls)
	}
	if _, err := NewTranslations(store, generator, "v2").Ensure(t.Context(), "fr"); err != nil || calls != 2 {
		t.Fatal("version did not invalidate catalog", err, calls)
	}
}

func TestTranslationsIgnoreOldDistrictCatalog(t *testing.T) {
	old := EnglishCatalog()
	old["location"] = "Old districts"
	store := &translationMemoryStore{rows: map[string]domain.Translation{
		"frv1": {Language: "fr", Version: "v1", Texts: old},
	}}
	cache := NewTranslations(store, translationGeneratorFunc(func(context.Context, string) (map[string]string, error) {
		c := EnglishCatalog()
		c["location"] = "Quartiers"
		return c, nil
	}), "v2")
	if err := cache.Load(t.Context()); err != nil {
		t.Fatal(err)
	}
	if got := cache.Lookup("fr")["location"]; got != "Localities" {
		t.Fatal("old district catalog replaced locality fallback", got)
	}
	if c, err := cache.Ensure(t.Context(), "fr"); err != nil || c["location"] != "Quartiers" {
		t.Fatal("new locality catalog was not generated", c, err)
	}
	reloaded := NewTranslations(store, nil, "v2")
	if err := reloaded.Load(t.Context()); err != nil || reloaded.Lookup("fr")["location"] != "Quartiers" {
		t.Fatal("locality catalog was not saved", err)
	}
}

func TestTranslationsFallbackRetryAndCancellation(t *testing.T) {
	for _, broken := range []string{"generator", "validation", "store"} {
		t.Run(broken, func(t *testing.T) {
			store := &translationMemoryStore{fail: broken == "store"}
			calls := 0
			generator := translationGeneratorFunc(func(context.Context, string) (map[string]string, error) {
				calls++
				if broken == "generator" {
					return nil, errors.New("unavailable")
				}
				return map[string]string{"nSource": "bad"}, nil
			})
			cache := NewTranslations(store, generator, "v1")
			for range 2 {
				c, err := cache.Ensure(t.Context(), "fr")
				if err != nil || c["nSource"] != "Source" {
					t.Fatal(c, err)
				}
			}
			if len(store.rows) != 0 || broken != "store" && calls != 2 {
				t.Fatal("fallback was cached", calls)
			}
			ctx, cancel := context.WithCancel(t.Context())
			cancel()
			if _, err := cache.Ensure(ctx, "fr"); !errors.Is(err, context.Canceled) {
				t.Fatal(err)
			}
		})
	}
}

func TestTranslationsConcurrentWaiterCancellation(t *testing.T) {
	entered, release := make(chan struct{}), make(chan struct{})
	cache := NewTranslations(&translationMemoryStore{}, translationGeneratorFunc(func(ctx context.Context, _ string) (map[string]string, error) {
		close(entered)
		select {
		case <-release:
			return EnglishCatalog(), nil
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}), "v1")
	done := make(chan error, 1)
	go func() { _, err := cache.Ensure(t.Context(), "fr"); done <- err }()
	<-entered
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := cache.Ensure(ctx, "fr"); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if cache.Lookup("de")["nSource"] != "Quelle" {
		t.Fatal("other language blocked")
	}
	close(release)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

func TestCatalogFourthLanguageSummaryAndDelivery(t *testing.T) {
	c := EnglishCatalog()
	c["rooms"] = "Pièces"
	c["range"] = "de {min} inclus à {max} exclu"
	c["openListing"] = "Voir l'annonce"
	summary := (FilterSummary{language: "fr", catalog: c}).Format(domain.ApartmentFilter{Rooms: &domain.RoomFilter{Min: intPtr(2), Max: intPtr(3)}})
	if !strings.Contains(summary, "Pièces: de 2 inclus à 3 exclu") {
		t.Fatal(summary)
	}
	for _, key := range []string{"range", "nSource", "openListing", "openMap"} {
		bad := maps.Clone(c)
		delete(bad, key)
		if validateCatalog(bad) == nil {
			t.Fatal("missing key accepted", key)
		}
	}
	for _, value := range []string{"", "a\nb", "{bad}", strings.Repeat("x", 513)} {
		bad := maps.Clone(c)
		bad["nSource"] = value
		if validateCatalog(bad) == nil {
			t.Fatal("bad value accepted")
		}
	}
	for _, key := range []string{"openListing", "openMap"} {
		bad := maps.Clone(c)
		bad[key] = strings.Repeat("x", 65)
		if validateCatalog(bad) == nil {
			t.Fatal("long button label accepted", key)
		}
	}
}

func TestCatalogDialogueActivationAndFinalButtons(t *testing.T) {
	cache := NewTranslations(&translationMemoryStore{}, translationGeneratorFunc(func(context.Context, string) (map[string]string, error) {
		c := EnglishCatalog()
		c["rooms"] = "Pièces"
		c["nRooms"] = "pièces"
		c["openMap"] = "Carte"
		c["openListing"] = "Voir l'annonce"
		return c, nil
	}), "v1")
	store, filters, tools := newTools(t, 6)
	filters.translations = cache
	output := &replyRecorder{}
	model := &scriptedModel{replies: []ModelReply{toolReply("prepare", "prepare_activation", `{"language":"fr"}`), {Text: "Hidden"}}}
	session, err := NewDialogue(model, tools, &conversationStoreStub{}, output, 8)
	if err != nil {
		t.Fatal(err)
	}
	if err := session.Handle(t.Context(), "ready", ""); err != nil {
		t.Fatal(err)
	}
	if !output.contains("Pièces") || readActive(t, store, testUserID) != nil {
		t.Fatal("summary did not await confirmation", output.output)
	}
	prompt, err := session.ConfirmationPrompt(t.Context())
	if err != nil || !strings.Contains(prompt, "yes/no") {
		t.Fatal(prompt, err)
	}
	if err := session.Handle(t.Context(), "yes", ""); err != nil {
		t.Fatal(err)
	}
	active := readActive(t, store, testUserID)
	if active == nil || active.NotificationLanguage != "fr" {
		t.Fatal(active)
	}
	p, delivery, sender, _ := deliveryFixture()
	p.translations = cache
	sender.before = func() { delivery.state.Filter.NotificationLanguage = "fr" }
	if _, err := p.ProcessOne(t.Context()); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(sender.text, "🏠 2.5 pièces") || len(sender.links) != 2 || sender.links[0].Text != "🔗 Voir l'annonce" || sender.links[1].Text != "🗺 Carte" {
		t.Fatal(sender.text, sender.links)
	}
}

func TestActivationReturnsNormalizedLanguage(t *testing.T) {
	_, _, tools := newTools(t, 4)
	result := tools.Execute(t.Context(), "prepare_activation", []byte(`{"language":" RU "}`))
	if !result.OK || result.Result.(ActivationSummary).Language != "ru" {
		t.Fatal(result)
	}
}

type observedWaitContext struct {
	context.Context
	selected chan struct{}
	once     sync.Once
}

func (c *observedWaitContext) Done() <-chan struct{} {
	c.once.Do(func() { close(c.selected) })
	return c.Context.Done()
}

func TestTranslationsCoalescesInFlightWaiter(t *testing.T) {
	entered, release := make(chan struct{}), make(chan struct{})
	calls := 0
	cache := NewTranslations(&translationMemoryStore{}, translationGeneratorFunc(func(context.Context, string) (map[string]string, error) {
		calls++
		close(entered)
		<-release
		return EnglishCatalog(), nil
	}), "v1")
	first := make(chan error, 1)
	go func() { _, err := cache.Ensure(t.Context(), "fr"); first <- err }()
	<-entered
	ctx, cancel := context.WithCancel(t.Context())
	observed := &observedWaitContext{Context: ctx, selected: make(chan struct{})}
	second := make(chan error, 1)
	go func() { _, err := cache.Ensure(observed, "fr"); second <- err }()
	<-observed.selected
	cancel()
	if err := <-second; !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	close(release)
	if err := <-first; err != nil {
		t.Fatal(err)
	}
	if calls != 1 {
		t.Fatal("duplicate generation", calls)
	}
}
