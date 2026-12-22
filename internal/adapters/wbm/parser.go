package wbm

import (
	"encoding/json"
	"errors"
	"log/slog"
	"math"
	"regexp"
	"strings"

	"apartbot/internal/domain"
)

// exposeURL plus the flat ID is the exposé link that inberlinwohnen.de uses.
// WBM's own page links the same exposé by title. With the same form, a user
// gets a flat from both websites only once.
const exposeURL = "https://www.wbm.de/wohnungen-berlin/angebote/details/?tx_openimmo_immobilie[immobilie]="

var (
	idPattern      = regexp.MustCompile(`^[0-9A-Za-z./_-]+$`)
	addressPattern = regexp.MustCompile(`^[^,].*, [0-9]{5} Berlin$`)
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

	if !idPattern.MatchString(item.ID) {
		return domain.Listing{}, parseError("missing_id", "offer has no valid ID")
	}

	rooms, err := number(item.Properties["Zimmer"], "")
	if err != nil || rooms <= 0 {
		return domain.Listing{}, parseError("invalid_rooms", "offer has no valid room count")
	}

	price, err := number(item.Properties["Warmmiete"], "€")
	if err != nil || price <= 0 {
		return domain.Listing{}, parseError("invalid_price", "offer has no valid warm rent")
	}

	area, err := number(item.Properties["Größe"], "m²")
	if err != nil || area <= 0 {
		return domain.Listing{}, parseError("invalid_area", "offer has no valid living space")
	}

	if !addressPattern.MatchString(item.Address) {
		return domain.Listing{}, parseError("missing_address", "offer has no full Berlin address")
	}

	listing := domain.Listing{RentalPeriod: "long", Rooms: rooms, PriceEUR: int(math.Round(price)), Address: item.Address,
		URL: exposeURL + item.ID, ExternalID: item.ID, Area: &area, Localities: domain.LocalitiesFromAddress(item.Address)}
	if err := listing.Validate(); err != nil {
		return domain.Listing{}, parseError("invalid_listing", err.Error())
	}

	return listing, nil
}

// number reads German numbers such as "1.784,15 €", "71,70 m²" and "3".
func number(text, unit string) (float64, error) {
	return domain.ParseGermanNumber(strings.TrimSuffix(strings.TrimSpace(text), unit))
}

func parseError(code, reason string) error {
	return &domain.ListingParseError{Code: code, Reason: reason}
}
