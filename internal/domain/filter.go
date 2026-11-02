package domain

import (
	"fmt"
	"reflect"
	"slices"

	"github.com/google/uuid"
)

var districts = []string{"Mitte", "Friedrichshain-Kreuzberg", "Pankow", "Charlottenburg-Wilmersdorf", "Spandau", "Steglitz-Zehlendorf", "Tempelhof-Schöneberg", "Neukölln", "Treptow-Köpenick", "Marzahn-Hellersdorf", "Lichtenberg", "Reinickendorf"}

type IntRange struct {
	Min *int `json:"min"`
	Max *int `json:"max"`
}

func (r *IntRange) validate(minimum int) error {
	if r == nil {
		return nil
	}

	if r.Min == nil && r.Max == nil {
		return fmt.Errorf("a range must have at least one bound")
	}

	if r.Min != nil && *r.Min < minimum || r.Max != nil && *r.Max < minimum {
		return fmt.Errorf("range bounds must be at least %d", minimum)
	}

	if r.Min != nil && r.Max != nil && *r.Min >= *r.Max {
		return fmt.Errorf("min must be less than max")
	}

	return nil
}

func (r *IntRange) clone() *IntRange {
	if r == nil {
		return nil
	}

	copy := *r
	if r.Min != nil {
		n := *r.Min
		copy.Min = &n
	}

	if r.Max != nil {
		n := *r.Max
		copy.Max = &n
	}

	return &copy
}

type ApartmentFilter struct {
	ID                   uuid.UUID `json:"-"`
	NotificationLanguage string    `json:"-"`
	RentalPeriod         *string   `json:"rental_period"`
	Rooms                *IntRange `json:"rooms"`
	Price                *IntRange `json:"price"`
	Location             []string  `json:"location"`
	Space                *IntRange `json:"-"` // Kept for stored filters; area filtering is disabled.
}

func (f ApartmentFilter) Validate() error {
	if f.RentalPeriod != nil && *f.RentalPeriod != "long" && *f.RentalPeriod != "short" {
		return fmt.Errorf("rental_period must be long, short or null")
	}

	for _, field := range []struct {
		name    string
		value   *IntRange
		minimum int
	}{{"rooms", f.Rooms, 1}, {"price", f.Price, 0}} {
		if err := field.value.validate(field.minimum); err != nil {
			return fmt.Errorf("%s: %w", field.name, err)
		}
	}

	if f.Location != nil && len(f.Location) == 0 {
		return fmt.Errorf("location must contain at least one district")
	}

	for _, d := range f.Location {
		if !slices.Contains(districts, d) {
			return fmt.Errorf("unknown district: %s", d)
		}
	}

	return nil
}

func (f ApartmentFilter) Clone() ApartmentFilter {
	copy := f
	if f.RentalPeriod != nil {
		s := *f.RentalPeriod
		copy.RentalPeriod = &s
	}

	copy.Rooms, copy.Price, copy.Space = f.Rooms.clone(), f.Price.clone(), f.Space.clone()
	copy.Location = slices.Clone(f.Location)
	if copy.Location != nil {
		slices.Sort(copy.Location)
		copy.Location = slices.Compact(copy.Location)
	}

	return copy
}

func (f ApartmentFilter) Equal(other ApartmentFilter) bool {
	left, right := f.Clone(), other.Clone()
	left.ID, right.ID = uuid.Nil, uuid.Nil
	left.NotificationLanguage, right.NotificationLanguage = "", ""
	left.Space, right.Space = nil, nil
	return reflect.DeepEqual(left, right)
}

func Districts() []string { return slices.Clone(districts) }
