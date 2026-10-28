package service

import (
	"encoding/json"
	"fmt"
	"strings"

	"apartbot/internal/domain"
)

type filterPatch map[string]json.RawMessage

func (p filterPatch) changes() (domain.FilterChanges, error) {
	var changes domain.FilterChanges

	for name, raw := range p {
		var target any
		switch name {
		case "rental_period":
			changes.RentalPeriod.Present = true
			target = &changes.RentalPeriod.Value
		case "rooms":
			changes.Rooms.Present = true
			target = &changes.Rooms.Value
		case "price":
			changes.Price.Present = true
			target = &changes.Price.Value
		case "space":
			changes.Space.Present = true
			target = &changes.Space.Value
		case "location":
			changes.Location.Present = true
			target = &changes.Location.Value
		default:
			return domain.FilterChanges{}, fmt.Errorf("unknown filter field: %s", name)
		}

		decoder := json.NewDecoder(strings.NewReader(string(raw)))
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(target); err != nil {
			return domain.FilterChanges{}, fmt.Errorf("%s: %w", name, err)
		}
	}

	return changes, nil
}
