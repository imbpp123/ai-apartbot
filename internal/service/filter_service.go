package service

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"

	"apartbot/internal/domain"
)

type FilterService struct {
	translations *Translations
	catalog      TextCatalog
	userID       uuid.UUID
	repository   FilterStore
	prepared     *domain.ApartmentFilter
	revision     uint64
}

func NewFilterService(repository FilterStore, userID uuid.UUID, translations ...*Translations) (*FilterService, error) {
	user := domain.User{ID: userID}
	if err := user.Validate(); err != nil {
		return nil, err
	}

	s := &FilterService{repository: repository, userID: userID}
	if len(translations) > 0 {
		s.translations = translations[0]
	}
	return s, nil
}

func (s *FilterService) ReadEditable(ctx context.Context) (domain.ApartmentFilter, error) {
	f, err := s.repository.ReadEditable(ctx, s.userID)
	if errors.Is(err, domain.ErrFilterNotFound) {
		return domain.ApartmentFilter{}, nil
	}

	return f, err
}

func (s *FilterService) ReadActive(ctx context.Context) (*domain.ApartmentFilter, error) {
	f, err := s.repository.ReadActive(ctx, s.userID)
	if errors.Is(err, domain.ErrFilterNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}

	return &f, nil
}

func (s *FilterService) Update(ctx context.Context, changes domain.FilterChanges) (domain.ApartmentFilter, error) {
	current, err := s.ReadEditable(ctx)
	if err != nil {
		return domain.ApartmentFilter{}, err
	}

	updated, err := changes.Apply(current)
	if err != nil {
		return domain.ApartmentFilter{}, err
	}

	if !current.Equal(updated) {
		if err := s.repository.SaveEditable(ctx, s.userID, updated); err != nil {
			return domain.ApartmentFilter{}, err
		}

		s.prepared = nil
		s.revision++
	}

	return updated, nil
}

func (s *FilterService) Prepare(ctx context.Context, language string) (string, error) {
	s.prepared = nil
	f, err := s.ReadEditable(ctx)
	if err != nil {
		return "", err
	}

	if err := f.Validate(); err != nil {
		return "", err
	}
	language, err = NormalizeLanguage(language)
	if err != nil {
		return "", err
	}
	if s.translations != nil {
		s.catalog, err = s.translations.Ensure(ctx, language)
		if err != nil {
			return "", err
		}
	}
	f.NotificationLanguage = language
	s.prepared = &f
	s.revision++

	return (FilterSummary{language: language, catalog: s.catalog}).Format(f), nil
}

func (s *FilterService) Activate(ctx context.Context) (domain.ApartmentFilter, error) {
	if s.prepared == nil {
		return domain.ApartmentFilter{}, fmt.Errorf("prepare a filter summary before activation")
	}

	current, err := s.ReadEditable(ctx)
	if err != nil {
		s.prepared = nil
		return domain.ApartmentFilter{}, err
	}

	if err := current.Validate(); err != nil {
		return domain.ApartmentFilter{}, err
	}

	if !current.Equal(*s.prepared) {
		s.prepared = nil
		return domain.ApartmentFilter{}, fmt.Errorf("filter changed; prepare a new summary")
	}

	f := s.prepared.Clone()
	if err := s.repository.SaveActive(ctx, s.userID, f); err != nil {
		return domain.ApartmentFilter{}, err
	}
	s.prepared = nil
	s.revision++

	return f, nil
}
