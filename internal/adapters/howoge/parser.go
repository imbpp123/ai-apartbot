package howoge

import (
	"encoding/json"
	"errors"
	"log/slog"
	"math"
	"regexp"
	"strings"

	"apartbot/internal/domain"
)

// flatURL is the start of every flat link. The inberlinwohnen source writes
// the same links, so a user gets a flat only once.
const flatURL = "https://www.howoge.de/immobiliensuche/wohnungssuche/detail/"

// titlePattern splits "<street and number>, <postal code> <city>".
var titlePattern = regexp.MustCompile(`^(.*\S)\s*,\s*([0-9]{5})\s+(\S.*)$`)

// Parser builds a listing from one flat of the search.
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
	var item flat
	if err := json.Unmarshal(payload, &item); err != nil {
		return domain.Listing{}, parseError("invalid_payload", "flat is not valid JSON")
	}

	id, ok := flatID(item.Link)
	if !ok {
		return domain.Listing{}, parseError("missing_id", "flat has no link with its number")
	}

	address, city, ok := splitTitle(item.Title)
	if !ok {
		return domain.Listing{}, parseError("missing_address", "flat has no full address")
	}

	if city != "Berlin" {
		return domain.Listing{}, parseError("not_berlin", "flat is not in Berlin")
	}

	if item.Rooms <= 0 {
		return domain.Listing{}, parseError("invalid_rooms", "flat has no valid room count")
	}

	if item.Rent <= 0 {
		return domain.Listing{}, parseError("invalid_price", "flat has no valid warm rent")
	}

	if item.Area <= 0 {
		return domain.Listing{}, parseError("invalid_area", "flat has no valid living space")
	}

	if district := strings.TrimSpace(item.District); district != "" {
		address += ", " + district
	}

	listing := domain.Listing{RentalPeriod: "long", Rooms: item.Rooms, PriceEUR: int(math.Round(item.Rent)), Address: address,
		URL: flatURL + id + ".html", ExternalID: id, Area: &item.Area, Localities: domain.LocalitiesFromAddress(address)}
	if err := listing.Validate(); err != nil {
		return domain.Listing{}, parseError("invalid_listing", err.Error())
	}

	return listing, nil
}

// splitTitle returns the address and the city of a title such as
// "Teststraße 1, 13125 Berlin".
func splitTitle(title string) (address, city string, ok bool) {
	match := titlePattern.FindStringSubmatch(strings.Join(strings.Fields(title), " "))
	if match == nil {
		return "", "", false
	}

	return match[1] + ", " + match[2] + " " + match[3], match[3], true
}

func parseError(code, reason string) error {
	return &domain.ListingParseError{Code: code, Reason: reason}
}
