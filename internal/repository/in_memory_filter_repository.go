package repository

import "apartbot/internal/domain"

type InMemoryFilterRepository struct {
	editable domain.ApartmentFilter
	active   *domain.ApartmentFilter
}

func (r *InMemoryFilterRepository) ReadEditable() domain.ApartmentFilter { return r.editable.Clone() }

func (r *InMemoryFilterRepository) SaveEditable(f domain.ApartmentFilter) error {
	r.editable = f.Clone()
	return nil
}

func (r *InMemoryFilterRepository) ReadActive() *domain.ApartmentFilter {
	if r.active == nil {
		return nil
	}

	f := r.active.Clone()
	return &f
}

func (r *InMemoryFilterRepository) SaveActive(f domain.ApartmentFilter) error {
	copy := f.Clone()
	r.active = &copy
	return nil
}
