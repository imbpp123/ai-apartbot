package service

import (
	"fmt"
	"strings"

	"apartbot/internal/domain"
)

type FilterSummary struct{}

func (FilterSummary) formatRange(r *domain.IntRange) string {
	if r == nil {
		return "no restrictions"
	}

	if r.Min == nil {
		return fmt.Sprintf("up to %d", *r.Max)
	}

	if r.Max == nil {
		return fmt.Sprintf("from %d", *r.Min)
	}

	if *r.Min == *r.Max {
		return fmt.Sprint(*r.Min)
	}

	return fmt.Sprintf("from %d to %d", *r.Min, *r.Max)
}

func (s FilterSummary) Format(f domain.ApartmentFilter) string {
	period, location := "no restrictions", "all of Berlin"
	if f.RentalPeriod != nil {
		period = *f.RentalPeriod + "-term"
	}

	if f.Location != nil {
		location = strings.Join(f.Clone().Location, ", ")
	}

	text := fmt.Sprintf("Rental period: %s\nRooms: %s\nPrice (€/month): %s\nLocation (Bezirk): %s\nArea (m²): %s", period, s.formatRange(f.Rooms), s.formatRange(f.Price), location, s.formatRange(f.Space))
	if f.Equal(domain.ApartmentFilter{}) {
		text += "\nYou will receive all incoming messages."
	}

	return text
}
