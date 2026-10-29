package service

import (
	"fmt"
	"strings"

	"apartbot/internal/domain"
)

type FilterSummary struct {
	language string
}

func (s FilterSummary) formatRange(r *domain.IntRange) string {
	text := activationText(s).messages()
	if r == nil {
		return text.unrestricted
	}

	if r.Min == nil {
		return fmt.Sprintf("%s %d", text.maximum, *r.Max)
	}

	if r.Max == nil {
		return fmt.Sprintf("%s %d", text.minimum, *r.Min)
	}

	if *r.Min == *r.Max {
		return fmt.Sprint(*r.Min)
	}

	return fmt.Sprintf(text.interval, *r.Min, *r.Max)
}

func (s FilterSummary) Format(f domain.ApartmentFilter) string {
	messages := activationText(s).messages()
	period, location := messages.unrestricted, messages.allBerlin
	if f.RentalPeriod != nil {
		period = messages.longTerm
		if *f.RentalPeriod == "short" {
			period = messages.shortTerm
		}
	}

	if f.Location != nil {
		location = strings.Join(f.Clone().Location, ", ")
	}

	text := fmt.Sprintf("%s: %s\n%s: %s\n%s: %s\n%s: %s\n%s: %s", messages.period, period, messages.rooms, s.formatRange(f.Rooms), messages.price, s.formatRange(f.Price), messages.location, location, messages.area, s.formatRange(f.Space))
	if f.Equal(domain.ApartmentFilter{}) {
		text += "\n" + messages.allMessages
	}

	return text
}
