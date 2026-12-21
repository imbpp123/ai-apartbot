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

// formatRooms describes a room range. Its maximum is not included.
func (s FilterSummary) formatRooms(r *domain.IntRange) string {
	return s.formatRange(r, "maximum", "range")
}

// formatPrice describes a price range. Its maximum is included.
func (s FilterSummary) formatPrice(r *domain.IntRange) string {
	return s.formatRange(r, "priceMaximum", "priceRange")
}

func (s FilterSummary) formatRange(r *domain.IntRange, maximumKey, rangeKey string) string {
	catalog := s.catalog
	if catalog == nil {
		catalog = builtInCatalog(s.language)
	}

	if r == nil {
		return catalog["unrestricted"]
	}

	if r.Min == nil {
		return strings.ReplaceAll(catalog[maximumKey], "{max}", strconv.Itoa(*r.Max))
	}

	if r.Max == nil {
		return strings.ReplaceAll(catalog["minimum"], "{min}", strconv.Itoa(*r.Min))
	}

	return strings.NewReplacer("{min}", strconv.Itoa(*r.Min), "{max}", strconv.Itoa(*r.Max)).Replace(catalog[rangeKey])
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
		rooms = s.formatRooms(f.Rooms.Bounds())
	}

	text := fmt.Sprintf("%s: %s\n%s: %s\n%s: %s\n%s: %s", messages.period, period, messages.rooms, rooms, messages.price, s.formatPrice(f.Price), messages.location, location)
	if f.Equal(domain.ApartmentFilter{}) {
		text += "\n" + messages.allMessages
	}

	return text
}
