package domain

import (
	"slices"
	"time"

	"github.com/google/uuid"
)

type MatchStatus string

const (
	Matched          MatchStatus = "matched"
	NotMatched       MatchStatus = "not_matched"
	InsufficientData MatchStatus = "insufficient_data"
)

type MatchResult struct {
	Status MatchStatus
	Reason string
}

func MatchListing(listing Listing, filter ApartmentFilter) MatchResult {
	if err := filter.Validate(); err != nil {
		return MatchResult{InsufficientData, "invalid_filter"}
	}
	if err := listing.Validate(); err != nil {
		return MatchResult{InsufficientData, "invalid_listing"}
	}
	if filter.RentalPeriod != nil && *filter.RentalPeriod != listing.RentalPeriod {
		return MatchResult{NotMatched, "rental_period"}
	}
	if !inRange(listing.Rooms, filter.Rooms) {
		return MatchResult{NotMatched, "rooms"}
	}
	if filter.Price != nil && (filter.Price.Min != nil && listing.PriceEUR < *filter.Price.Min || filter.Price.Max != nil && listing.PriceEUR >= *filter.Price.Max) {
		return MatchResult{NotMatched, "price"}
	}
	if listing.Area != nil && !inRange(*listing.Area, filter.Space) {
		return MatchResult{NotMatched, "area"}
	}
	if filter.Location != nil && listing.District != "" && !slices.Contains(filter.Location, listing.District) {
		return MatchResult{NotMatched, "district"}
	}
	if filter.Space != nil && listing.Area == nil {
		return MatchResult{InsufficientData, "unknown_area"}
	}
	if filter.Location != nil && listing.District == "" {
		return MatchResult{InsufficientData, "unknown_district"}
	}
	return MatchResult{Matched, ""}
}

func inRange(value float64, bounds *IntRange) bool {
	return bounds == nil || (bounds.Min == nil || value >= float64(*bounds.Min)) && (bounds.Max == nil || value < float64(*bounds.Max))
}

type MatchingListing struct {
	Listing  Listing
	SentAt   time.Time
	ParsedAt time.Time
}

type Subscription struct {
	UserID     uuid.UUID
	TelegramID string
	Filter     ApartmentFilter
}

type Notification struct {
	ID               uuid.UUID
	Kind             string
	SourceMessageID  uuid.UUID
	AcceptanceStatus string
	AcceptanceReason string
	UserID           uuid.UUID
	ListingID        uuid.UUID
	TelegramID       string
	URL              string
	FilterSnapshot   ApartmentFilter
	Text             string
	CreatedAt        time.Time
	ExpiresAt        time.Time
	Status           string
}
