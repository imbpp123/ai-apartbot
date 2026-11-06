package service

import (
	"context"
	"log/slog"
	"maps"
	"sync"
	"time"

	"apartbot/internal/domain"
	"github.com/google/uuid"
)

type TranslationStore interface {
	Read(context.Context, string, string) (domain.Translation, error)
	List(context.Context, string) ([]domain.Translation, error)
	Save(context.Context, domain.Translation) (domain.Translation, error)
}

type TranslationGenerator interface {
	Generate(context.Context, string) (map[string]string, error)
}

type translationCall struct {
	done    chan struct{}
	catalog TextCatalog
	err     error
}

type Translations struct {
	store     TranslationStore
	generator TranslationGenerator
	version   string
	mu        sync.RWMutex
	catalogs  map[string]TextCatalog
	calls     map[string]*translationCall
	persisted map[string]bool
}

func NewTranslations(store TranslationStore, generator TranslationGenerator, version string) *Translations {
	return &Translations{store: store, generator: generator, version: version, catalogs: map[string]TextCatalog{"en": builtInCatalog("en"), "ru": builtInCatalog("ru"), "de": builtInCatalog("de")}, calls: make(map[string]*translationCall), persisted: make(map[string]bool)}
}

func (t *Translations) Load(ctx context.Context) error {
	rows, err := t.store.List(ctx, t.version)
	if err != nil {
		return err
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	for _, row := range rows {
		if language, err := NormalizeLanguage(row.Language); err == nil && language == row.Language && row.Version == t.version && validateCatalog(row.Texts) == nil {
			t.catalogs[language] = maps.Clone(row.Texts)
			t.persisted[language] = true
		}
	}
	return nil
}

func (t *Translations) Lookup(language string) TextCatalog {
	if t == nil {
		return builtInCatalog(language)
	}
	language, _ = NormalizeLanguage(language)
	t.mu.RLock()
	defer t.mu.RUnlock()
	c := t.catalogs[language]
	if c == nil {
		c = t.catalogs["en"]
	}
	return maps.Clone(c)
}

func (t *Translations) Ensure(ctx context.Context, language string) (TextCatalog, error) {
	language, err := NormalizeLanguage(language)
	if err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	t.mu.Lock()
	if c := t.catalogs[language]; c != nil && (language == "en" || t.persisted[language]) {
		t.mu.Unlock()
		return maps.Clone(c), nil
	}
	if call := t.calls[language]; call != nil {
		t.mu.Unlock()
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-call.done:
			return maps.Clone(call.catalog), call.err
		}
	}
	call := &translationCall{done: make(chan struct{})}
	t.calls[language] = call
	t.mu.Unlock()
	c, err := t.ensure(ctx, language)
	if err != nil && ctx.Err() == nil {
		slog.Warn("translation unavailable; using English fallback")
		c, err = t.Lookup("en"), nil
	}
	t.mu.Lock()
	call.catalog, call.err = c, err
	delete(t.calls, language)
	close(call.done)
	t.mu.Unlock()
	return maps.Clone(c), err
}

func (t *Translations) ensure(ctx context.Context, language string) (TextCatalog, error) {
	row, err := t.store.Read(ctx, language, t.version)
	if err != nil {
		return nil, err
	}
	if row.Texts != nil {
		if err := validateCatalog(row.Texts); err != nil {
			return nil, err
		}
	} else {
		var texts map[string]string
		if language == "ru" || language == "de" {
			texts = builtInCatalog(language)
		} else {
			generationCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
			defer cancel()
			texts, err = t.generator.Generate(generationCtx, language)
			if err != nil {
				return nil, err
			}
		}
		if err := validateCatalog(texts); err != nil {
			return nil, err
		}
		id, err := uuid.NewRandom()
		if err != nil {
			return nil, err
		}
		row, err = t.store.Save(ctx, domain.Translation{ID: id, Language: language, Version: t.version, Texts: texts})
		if err != nil {
			return nil, err
		}
		if err := validateCatalog(row.Texts); err != nil {
			return nil, err
		}
	}
	t.mu.Lock()
	t.catalogs[language] = maps.Clone(row.Texts)
	t.persisted[language] = true
	t.mu.Unlock()
	return maps.Clone(row.Texts), nil
}
