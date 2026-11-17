package domain

type Change[T any] struct {
	Present bool
	Value   T
}

type FilterChanges struct {
	RentalPeriod Change[*string]
	Rooms        Change[*RoomFilter]
	Price        Change[*IntRange]
	Location     Change[[]string]
	Space        Change[*IntRange]
}

func (c FilterChanges) Apply(current ApartmentFilter) (ApartmentFilter, error) {
	updated := current.Clone()
	if c.RentalPeriod.Present {
		updated.RentalPeriod = c.RentalPeriod.Value
	}

	if c.Rooms.Present {
		updated.Rooms = c.Rooms.Value
	}

	if c.Price.Present {
		updated.Price = c.Price.Value
	}

	if c.Location.Present {
		updated.Location = c.Location.Value
	}

	if c.Space.Present {
		updated.Space = c.Space.Value
	}

	if err := updated.Validate(); err != nil {
		return ApartmentFilter{}, err
	}

	return updated.Clone(), nil
}
