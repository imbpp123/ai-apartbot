package domain

import (
	"fmt"
	"math"
	"slices"
	"strings"

	"github.com/google/uuid"
)

type Listing struct {
	ID               uuid.UUID
	SourceMessageID  uuid.UUID
	RentalPeriod     string
	Rooms            float64
	PriceEUR         int
	Address          string
	Localities       []string
	URL              string
	ExternalID       string
	Area             *float64
	Paywall          bool
	ExchangeRequired bool
	// Parser names the parser that built the listing. It is read, not stored.
	Parser string
}

func (l Listing) Validate() error {
	if l.RentalPeriod != "long" && l.RentalPeriod != "short" {
		return fmt.Errorf("rental period must be long or short")
	}
	if l.Rooms <= 0 || math.IsNaN(l.Rooms) || math.IsInf(l.Rooms, 0) {
		return fmt.Errorf("rooms must be a positive number")
	}
	if l.PriceEUR < 0 {
		return fmt.Errorf("price must not be negative")
	}
	if strings.TrimSpace(l.Address) == "" || strings.TrimSpace(l.URL) == "" || strings.TrimSpace(l.ExternalID) == "" {
		return fmt.Errorf("address, URL and external ID are required")
	}
	for i, locality := range l.Localities {
		if !slices.Contains(localities, locality) {
			return fmt.Errorf("unknown listing locality")
		}

		if slices.Contains(l.Localities[:i], locality) {
			return fmt.Errorf("duplicate listing locality")
		}
	}
	if l.Area != nil && (*l.Area <= 0 || math.IsNaN(*l.Area) || math.IsInf(*l.Area, 0)) {
		return fmt.Errorf("area must be a positive number")
	}
	return nil
}

type ListingParseResult struct {
	ID              uuid.UUID
	SourceMessageID uuid.UUID
	Parser          string
	Version         string
	Status          string
	ReasonCode      string
	Reason          string
	Listing         *Listing
}

type ListingParseError struct {
	Code   string
	Reason string
}

func (e *ListingParseError) Error() string {
	return e.Reason
}
