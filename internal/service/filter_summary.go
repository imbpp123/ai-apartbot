package service

import (
	"fmt"
	"strconv"
	"strings"

	"apartbot/internal/domain"
)

type FilterSummary struct {
	language string
	catalog  TextCatalog
}

func (s FilterSummary) formatRange(r *domain.IntRange) string {
	if s.catalog != nil {
		c := s.catalog
		if r == nil {
			return c["unrestricted"]
		}
		if r.Min == nil {
			return strings.ReplaceAll(c["maximum"], "{max}", fmt.Sprint(*r.Max))
		}
		if r.Max == nil {
			return strings.ReplaceAll(c["minimum"], "{min}", fmt.Sprint(*r.Min))
		}
		return strings.NewReplacer("{min}", fmt.Sprint(*r.Min), "{max}", fmt.Sprint(*r.Max)).Replace(c["range"])
	}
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

	var rooms string
	if f.Rooms != nil && f.Rooms.Exact != nil {
		rooms = strconv.FormatFloat(*f.Rooms.Exact, 'f', -1, 64)
	} else {
		rooms = s.formatRange(f.Rooms.Bounds())
	}

	text := fmt.Sprintf("%s: %s\n%s: %s\n%s: %s\n%s: %s", messages.period, period, messages.rooms, rooms, messages.price, s.formatRange(f.Price), messages.location, location)
	if f.Equal(domain.ApartmentFilter{}) {
		text += "\n" + messages.allMessages
	}

	return text
}
