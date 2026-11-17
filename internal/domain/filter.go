package domain

import (
	"fmt"
	"math"
	"reflect"
	"slices"

	"github.com/google/uuid"
)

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

	return &IntRange{Min: cloneNumber(r.Min), Max: cloneNumber(r.Max)}
}

func cloneNumber[T int | float64](value *T) *T {
	if value == nil {
		return nil
	}

	return new(*value)
}

type RoomFilter struct {
	Min   *int     `json:"min"`
	Max   *int     `json:"max"`
	Exact *float64 `json:"exact,omitempty"`
}

func (r *RoomFilter) Bounds() *IntRange {
	if r == nil || r.Exact != nil {
		return nil
	}

	return &IntRange{Min: r.Min, Max: r.Max}
}

func (r *RoomFilter) validate() error {
	if r == nil || r.Exact == nil {
		return r.Bounds().validate(1)
	}

	if r.Min != nil || r.Max != nil {
		return fmt.Errorf("exact cannot be combined with room bounds")
	}

	if *r.Exact <= 0 || math.IsNaN(*r.Exact) || math.IsInf(*r.Exact, 0) {
		return fmt.Errorf("exact must be a positive number")
	}

	return nil
}

func (r *RoomFilter) clone() *RoomFilter {
	if r == nil {
		return nil
	}

	return &RoomFilter{Min: cloneNumber(r.Min), Max: cloneNumber(r.Max), Exact: cloneNumber(r.Exact)}
}

type ApartmentFilter struct {
	ID                   uuid.UUID   `json:"-"`
	NotificationLanguage string      `json:"-"`
	RentalPeriod         *string     `json:"rental_period"`
	Rooms                *RoomFilter `json:"rooms"`
	Price                *IntRange   `json:"price"`
	Location             []string    `json:"location"`
	Space                *IntRange   `json:"-"` // Kept for stored filters; area filtering is disabled.
}

func (f ApartmentFilter) Validate() error {
	if f.RentalPeriod != nil && *f.RentalPeriod != "long" && *f.RentalPeriod != "short" {
		return fmt.Errorf("rental_period must be long, short or null")
	}

	if err := f.Rooms.validate(); err != nil {
		return fmt.Errorf("rooms: %w", err)
	}

	if err := f.Price.validate(0); err != nil {
		return fmt.Errorf("price: %w", err)
	}

	if f.Location != nil && len(f.Location) == 0 {
		return fmt.Errorf("location must contain at least one locality")
	}

	for _, d := range f.Location {
		if !slices.Contains(localities, d) {
			return fmt.Errorf("unknown locality: %s", d)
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
