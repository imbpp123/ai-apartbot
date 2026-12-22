package berlinovo

import (
	"encoding/json"
	"errors"
	"log/slog"
	"math"
	"regexp"
	"strconv"
	"strings"

	"apartbot/internal/domain"
)

// siteURL is the German site. The list gives paths without the language part.
const siteURL = "https://www.berlinovo.de/de"

var cityPattern = regexp.MustCompile(`^[0-9]{5} Berlin$`)

type flat struct {
	Path      string `json:"url"`
	Rooms     string `json:"basic_rooms"`
	Area      string `json:"basic_net_area"`
	TotalRent string `json:"basic_total_rent"`
	Address   string `json:"location_address"`
}

// Parser builds a listing from one flat of the list.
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

	if !pathPattern.MatchString(item.Path) {
		return domain.Listing{}, parseError("missing_id", "flat has no exposé path")
	}

	rooms, ok := positive(item.Rooms)
	if !ok {
		return domain.Listing{}, parseError("invalid_rooms", "flat has no valid room count")
	}

	price, ok := positive(item.TotalRent)
	if !ok {
		return domain.Listing{}, parseError("invalid_price", "flat has no valid total rent")
	}

	area, ok := positive(item.Area)
	if !ok {
		return domain.Listing{}, parseError("invalid_area", "flat has no valid living space")
	}

	address, ok := berlinAddress(item.Address)
	if !ok {
		return domain.Listing{}, parseError("missing_address", "flat has no full Berlin address")
	}

	listing := domain.Listing{RentalPeriod: "long", Rooms: rooms, PriceEUR: int(math.Round(price)), Address: address,
		URL: siteURL + item.Path, ExternalID: item.Path, Area: &area, Localities: domain.LocalitiesFromAddress(address)}
	if err := listing.Validate(); err != nil {
		return domain.Listing{}, parseError("invalid_listing", err.Error())
	}

	return listing, nil
}

// berlinAddress turns the lines "<street and number>", "<postal code> Berlin"
// and "Deutschland" into "<street and number>, <postal code> Berlin".
func berlinAddress(text string) (string, bool) {
	lines := strings.Split(text, "\n")
	if len(lines) < 2 {
		return "", false
	}

	street := strings.Join(strings.Fields(lines[0]), " ")
	city := strings.Join(strings.Fields(lines[1]), " ")
	if street == "" || !cityPattern.MatchString(city) {
		return "", false
	}

	return street + ", " + city, true
}

// positive reads numbers with a decimal point, such as "597.12" and "3".
func positive(text string) (float64, bool) {
	value, err := strconv.ParseFloat(strings.TrimSpace(text), 64)
	if err != nil || math.IsNaN(value) || math.IsInf(value, 0) || value <= 0 {
		return 0, false
	}

	return value, true
}

func parseError(code, reason string) error {
	return &domain.ListingParseError{Code: code, Reason: reason}
}
