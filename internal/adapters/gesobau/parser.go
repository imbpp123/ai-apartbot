package gesobau

import (
	"encoding/json"
	"errors"
	"log/slog"
	"math"
	"regexp"
	"strings"

	"apartbot/internal/domain"
)

var postalCodePattern = regexp.MustCompile(`^[0-9]{5}$`)

type flat struct {
	Object     string   `json:"objekt_nr_extern_stringS"`
	City       string   `json:"ort_stringS"`
	Street     string   `json:"adresse_stringS"`
	PostalCode string   `json:"plz_stringS"`
	Locations  []string `json:"location_stringM"`
	Rooms      float64  `json:"zimmer_intS"`
	Area       float64  `json:"wohnflaeche_floatS"`
	WarmRent   float64  `json:"warmmiete_floatS"`
}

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

	number, link, ok := domain.GesobauObject(strings.TrimSpace(item.Object))
	if !ok {
		return domain.Listing{}, parseError("missing_id", "flat has no object number")
	}

	if strings.TrimSpace(item.City) != "Berlin" {
		return domain.Listing{}, parseError("not_berlin", "flat is not in Berlin")
	}

	if item.Rooms <= 0 {
		return domain.Listing{}, parseError("invalid_rooms", "flat has no valid room count")
	}

	if item.WarmRent <= 0 {
		return domain.Listing{}, parseError("invalid_price", "flat has no valid warm rent")
	}

	if item.Area <= 0 {
		return domain.Listing{}, parseError("invalid_area", "flat has no valid living space")
	}

	street := strings.Join(strings.Fields(item.Street), " ")
	postalCode := strings.TrimSpace(item.PostalCode)
	if street == "" || !postalCodePattern.MatchString(postalCode) {
		return domain.Listing{}, parseError("missing_address", "flat has no full address")
	}

	address := street + ", " + postalCode + " Berlin"
	listing := domain.Listing{RentalPeriod: "long", Rooms: item.Rooms, PriceEUR: int(math.Round(item.WarmRent)), Address: address,
		URL: link, ExternalID: number, Area: &item.Area, Localities: localities(address, item.Locations)}
	if err := listing.Validate(); err != nil {
		return domain.Listing{}, parseError("invalid_listing", err.Error())
	}

	return listing, nil
}

// localities reads the Ortsteil from "<Bezirk>/<Ortsteil>". The mark
// "(Ortsteil)" is for names such as Reinickendorf that are also a Bezirk.
// Without a known Ortsteil the postal code decides.
func localities(address string, locations []string) []string {
	for _, location := range locations {
		if _, name, ok := strings.Cut(location, "/"); ok {
			address += ", " + strings.TrimSpace(name) + " (Ortsteil)"
		}
	}

	return domain.LocalitiesFromAddress(address)
}

func parseError(code, reason string) error {
	return &domain.ListingParseError{Code: code, Reason: reason}
}
