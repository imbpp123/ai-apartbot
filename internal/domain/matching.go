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
	if !filter.Rooms.matches(listing.Rooms) {
		return MatchResult{NotMatched, "rooms"}
	}
	if filter.Price != nil && (filter.Price.Min != nil && listing.PriceEUR < *filter.Price.Min || filter.Price.Max != nil && listing.PriceEUR >= *filter.Price.Max) {
		return MatchResult{NotMatched, "price"}
	}
	if filter.Location != nil && len(listing.Localities) == 0 {
		return MatchResult{InsufficientData, "unknown_locality"}
	}
	if filter.Location != nil && !slices.ContainsFunc(listing.Localities, func(locality string) bool {
		return slices.Contains(filter.Location, locality)
	}) {
		return MatchResult{NotMatched, "locality"}
	}
	return MatchResult{Matched, ""}
}

func (r *RoomFilter) matches(rooms float64) bool {
	if r == nil {
		return true
	}

	if r.Exact != nil {
		return rooms == *r.Exact
	}

	return (r.Min == nil || rooms >= float64(*r.Min)) && (r.Max == nil || rooms < float64(*r.Max))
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
