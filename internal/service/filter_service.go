package service

import (
	"fmt"

	"github.com/google/uuid"

	"apartbot/internal/domain"
)

type FilterService struct {
	userID     uuid.UUID
	repository FilterStore
	prepared   *domain.ApartmentFilter
	revision   uint64
}

func NewFilterService(repository FilterStore, userID uuid.UUID) (*FilterService, error) {
	user := domain.User{ID: userID}
	if err := user.Validate(); err != nil {
		return nil, err
	}

	return &FilterService{repository: repository, userID: userID}, nil
}

func (s *FilterService) ReadEditable() domain.ApartmentFilter {
	return s.repository.ReadEditable(s.userID)
}

func (s *FilterService) ReadActive() *domain.ApartmentFilter {
	return s.repository.ReadActive(s.userID)
}

func (s *FilterService) Update(changes domain.FilterChanges) (domain.ApartmentFilter, error) {
	current := s.ReadEditable()
	updated, err := changes.Apply(current)
	if err != nil {
		return domain.ApartmentFilter{}, err
	}

	if !current.Equal(updated) {
		if err := s.repository.SaveEditable(s.userID, updated); err != nil {
			return domain.ApartmentFilter{}, err
		}

		s.prepared = nil
		s.revision++
	}

	return updated, nil
}

func (s *FilterService) Prepare(language string) (string, error) {
	f := s.ReadEditable()
	if err := f.Validate(); err != nil {
		return "", err
	}
	s.prepared = &f
	s.revision++

	return (FilterSummary{language: language}).Format(f), nil
}

func (s *FilterService) Activate() (domain.ApartmentFilter, error) {
	if s.prepared == nil {
		return domain.ApartmentFilter{}, fmt.Errorf("prepare a filter summary before activation")
	}

	current := s.ReadEditable()
	if err := current.Validate(); err != nil {
		return domain.ApartmentFilter{}, err
	}

	if !current.Equal(*s.prepared) {
		s.prepared = nil
		return domain.ApartmentFilter{}, fmt.Errorf("filter changed; prepare a new summary")
	}

	f := s.prepared.Clone()
	if err := s.repository.SaveActive(s.userID, f); err != nil {
		return domain.ApartmentFilter{}, err
	}
	s.prepared = nil
	s.revision++

	return f, nil
}
