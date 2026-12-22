package degewo

import (
	"encoding/json"
	"errors"
	"log/slog"
	"math"
	"strings"

	"apartbot/internal/domain"
)

// Parser builds a listing from one flat that the client stored.
type Parser struct{}

func (Parser) Version() string {
	return "1"
}

func (Parser) Parse(message domain.SourceMessage) (domain.Listing, error) {
	listing, err := parse(message.Payload)
	if err != nil {
		var failure *domain.ListingParseError
		if errors.As(err, &failure) {
			slog.Error("web source offer rejected", "component", "websource", "source", Name, "message_id", message.ID, "reason", failure.Code)
		}

		return domain.Listing{}, err
	}

	listing.SourceMessageID = message.ID
	return listing, nil
}

func parse(payload []byte) (domain.Listing, error) {
	var item offerPayload
	if err := json.Unmarshal(payload, &item); err != nil {
		return domain.Listing{}, parseError("invalid_payload", "offer is not valid JSON")
	}

	if item.ID == "" {
		return domain.Listing{}, parseError("missing_id", "offer has no flat number")
	}

	rooms, err := domain.ParseGermanNumber(item.Details["Zimmer"])
	if err != nil || rooms <= 0 {
		return domain.Listing{}, parseError("invalid_rooms", "offer has no valid room count")
	}

	price, err := domain.ParseGermanNumber(strings.TrimSuffix(item.Details["Warmmiete"], "€"))
	if err != nil || price <= 0 {
		return domain.Listing{}, parseError("invalid_price", "offer has no valid warm rent")
	}

	area, err := domain.ParseGermanNumber(item.Details["m²"])
	if err != nil || area <= 0 {
		return domain.Listing{}, parseError("invalid_area", "offer has no valid living space")
	}

	if !berlinPattern.MatchString(item.Address) {
		return domain.Listing{}, parseError("missing_address", "offer has no full Berlin address")
	}

	if !strings.HasPrefix(item.Link, siteURL+"/") {
		return domain.Listing{}, parseError("invalid_link", "offer has no degewo link")
	}

	listing := domain.Listing{RentalPeriod: "long", Rooms: rooms, PriceEUR: int(math.Round(price)), Address: item.Address,
		URL: item.Link, ExternalID: item.ID, Area: &area, Localities: domain.LocalitiesFromAddress(item.Address)}
	if err := listing.Validate(); err != nil {
		return domain.Listing{}, parseError("invalid_listing", err.Error())
	}

	return listing, nil
}

func parseError(code, reason string) error {
	return &domain.ListingParseError{Code: code, Reason: reason}
}
