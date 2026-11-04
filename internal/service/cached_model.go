package service

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"sync"

	"apartbot/internal/domain"
)

const defaultIntroduction = "Hi! I help you set up apartment search filters in Berlin.\n\n" +
	"Tell me your budget, preferred localities (Ortsteile), number of rooms or rental period. Start with what you know; all fields are optional.\n\n" +
	"I will save your conditions and show the complete filter for your confirmation before activation."

type IntroductionStore interface {
	Read(context.Context, string, string) (domain.Introduction, error)
	Save(context.Context, domain.Introduction) error
}

type introductionCall struct {
	done chan struct{}
	text string
	err  error
}

type CachedModel struct {
	model   Model
	store   IntroductionStore
	version string
	mu      sync.Mutex
	calls   map[string]*introductionCall
}

func NewCachedModel(model Model, store IntroductionStore, version string) *CachedModel {
	return &CachedModel{model: model, store: store, version: version, calls: make(map[string]*introductionCall)}
}

func (m *CachedModel) Respond(ctx context.Context, history []domain.Message, technical []ModelExchange) (ModelReply, error) {
	return m.model.Respond(ctx, history, technical)
}

func (m *CachedModel) Introduce(ctx context.Context, language string) (string, error) {
	text, err := m.introduce(ctx, language)
	if err == nil {
		return text, nil
	}
	if ctx.Err() != nil {
		return "", ctx.Err()
	}

	slog.Warn("introduction unavailable; using English fallback")
	return defaultIntroduction, nil
}

func (m *CachedModel) introduce(ctx context.Context, language string) (string, error) {
	language = strings.ToLower(strings.TrimSpace(language))
	if language == "" {
		language = "en"
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}

	m.mu.Lock()
	if call := m.calls[language]; call != nil {
		m.mu.Unlock()
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case <-call.done:
			return call.text, call.err
		}
	}
	call := &introductionCall{done: make(chan struct{})}
	m.calls[language] = call
	m.mu.Unlock()

	call.text, call.err = m.loadIntroduction(ctx, language)

	m.mu.Lock()
	delete(m.calls, language)
	close(call.done)
	m.mu.Unlock()
	return call.text, call.err
}

func (m *CachedModel) loadIntroduction(ctx context.Context, language string) (string, error) {
	introduction, err := m.store.Read(ctx, language, m.version)
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(introduction.Content) != "" {
		return introduction.Content, nil
	}

	text, err := m.model.Introduce(ctx, language)
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(text) == "" {
		return "", fmt.Errorf("introduction must not be empty")
	}
	if err := m.store.Save(ctx, domain.Introduction{ID: introduction.ID, Language: language, Version: m.version, Content: text}); err != nil {
		return "", err
	}

	return text, nil
}
