package gewobag

import (
	"encoding/json"
	"errors"
	"log/slog"
	"math"
	"regexp"
	"strings"

	"apartbot/internal/domain"
)

const urlPrefix = "https://www.gewobag.de/"

// addressPattern matches "Daumstr. 54, 13599 Berlin/Spandau". The Bezirk after
// the slash is not used.
var addressPattern = regexp.MustCompile(`^(.*\S), ([0-9]{5}) Berlin(?:/.*)?$`)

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
		return domain.Listing{}, parseError("missing_id", "offer has no object number")
	}

	roomsText, areaText, _ := strings.Cut(item.Size, "|")
	rooms, err := number(roomsText, "Zimmer")
	if err != nil || rooms <= 0 {
		return domain.Listing{}, parseError("invalid_rooms", "offer has no valid room count")
	}

	area, err := number(areaText, "m²")
	if err != nil || area <= 0 {
		return domain.Listing{}, parseError("invalid_area", "offer has no valid living space")
	}

	// The site writes "ab" (from) before every rent.
	price, err := number(strings.TrimPrefix(item.Rent, "ab "), "€")
	if err != nil || price <= 0 {
		return domain.Listing{}, parseError("invalid_price", "offer has no valid total rent")
	}

	match := addressPattern.FindStringSubmatch(item.Address)
	if match == nil {
		return domain.Listing{}, parseError("missing_address", "offer has no full Berlin address")
	}

	address := match[1] + ", " + match[2] + " Berlin"
	// The site names the Ortsteil under the label "Bezirk". The mark tells
	// "Spandau" the Ortsteil from "Spandau" the Bezirk. An unknown name falls
	// back to the postal code.
	localities := domain.LocalitiesFromAddress(item.Locality + " (Ortsteil), " + address)

	if !strings.HasPrefix(item.Link, urlPrefix) {
		return domain.Listing{}, parseError("invalid_url", "offer has no Gewobag link")
	}

	// inberlinwohnen.de links to the same page without the last slash. With an
	// equal URL a user gets a flat from both sources only once.
	link := strings.TrimRight(item.Link, "/")

	listing := domain.Listing{RentalPeriod: "long", Rooms: rooms, PriceEUR: int(math.Round(price)), Address: address,
		URL: link, ExternalID: item.ID, Area: &area, Localities: localities}
	if err := listing.Validate(); err != nil {
		return domain.Listing{}, parseError("invalid_listing", err.Error())
	}

	return listing, nil
}

// number reads German numbers with a unit, such as "1.695,69€" and "84,89 m²".
func number(text, unit string) (float64, error) {
	return domain.ParseGermanNumber(strings.TrimSuffix(strings.TrimSpace(text), unit))
}

func parseError(code, reason string) error {
	return &domain.ListingParseError{Code: code, Reason: reason}
}
