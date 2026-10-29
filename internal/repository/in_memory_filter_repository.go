package repository

import (
	"github.com/google/uuid"

	"apartbot/internal/domain"
)

type InMemoryFilterRepository struct {
	editable map[uuid.UUID]domain.ApartmentFilter
	active   map[uuid.UUID]domain.ApartmentFilter
}

func (r *InMemoryFilterRepository) ReadEditable(id uuid.UUID) domain.ApartmentFilter {
	return r.editable[id].Clone()
}

func (r *InMemoryFilterRepository) SaveEditable(id uuid.UUID, f domain.ApartmentFilter) error {
	if r.editable == nil {
		r.editable = make(map[uuid.UUID]domain.ApartmentFilter)
	}

	r.editable[id] = f.Clone()
	return nil
}

func (r *InMemoryFilterRepository) ReadActive(id uuid.UUID) *domain.ApartmentFilter {
	active, exists := r.active[id]
	if !exists {
		return nil
	}

	f := active.Clone()
	return &f
}

func (r *InMemoryFilterRepository) SaveActive(id uuid.UUID, f domain.ApartmentFilter) error {
	if r.active == nil {
		r.active = make(map[uuid.UUID]domain.ApartmentFilter)
	}

	r.active[id] = f.Clone()
	return nil
}
