package repository

import "apartbot/internal/domain"

type FilterRepository struct {
	editable domain.ApartmentFilter
	active   *domain.ApartmentFilter
}

func (r *FilterRepository) ReadEditable() domain.ApartmentFilter { return r.editable.Clone() }

func (r *FilterRepository) SaveEditable(f domain.ApartmentFilter) error {
	if err := f.Validate(); err != nil {
		return err
	}
	r.editable = f.Clone()
	return nil
}

func (r *FilterRepository) ReadActive() *domain.ApartmentFilter {
	if r.active == nil {
		return nil
	}

	f := r.active.Clone()
	return &f
}

func (r *FilterRepository) SaveActive(f domain.ApartmentFilter) error {
	if err := f.Validate(); err != nil {
		return err
	}

	copy := f.Clone()
	r.active = &copy
	return nil
}
