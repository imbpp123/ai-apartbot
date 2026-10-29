package service

import (
	"fmt"

	"apartbot/internal/domain"
)

type FilterService struct {
	repository FilterStore
	prepared   *domain.ApartmentFilter
	revision   uint64
}

func NewFilterService(repository FilterStore) *FilterService {
	return &FilterService{repository: repository}
}

func (s *FilterService) Update(changes domain.FilterChanges) (domain.ApartmentFilter, error) {
	current := s.repository.ReadEditable()
	updated, err := changes.Apply(current)
	if err != nil {
		return domain.ApartmentFilter{}, err
	}

	if !current.Equal(updated) {
		if err := s.repository.SaveEditable(updated); err != nil {
			return domain.ApartmentFilter{}, err
		}

		s.prepared = nil
		s.revision++
	}

	return updated, nil
}

func (s *FilterService) Prepare(language string) (string, error) {
	f := s.repository.ReadEditable()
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

	current := s.repository.ReadEditable()
	if err := current.Validate(); err != nil {
		return domain.ApartmentFilter{}, err
	}

	if !current.Equal(*s.prepared) {
		s.prepared = nil
		return domain.ApartmentFilter{}, fmt.Errorf("filter changed; prepare a new summary")
	}

	f := s.prepared.Clone()
	if err := s.repository.SaveActive(f); err != nil {
		return domain.ApartmentFilter{}, err
	}
	s.prepared = nil
	s.revision++

	return f, nil
}
