package covivio

import (
	"encoding/json"
	"errors"
	"log/slog"
	"math"
	"strconv"
	"strings"

	"apartbot/internal/domain"
)

const urlPrefix = "https://www.covivio.immo/"

type object struct {
	ID               json.RawMessage `json:"id"`
	Objektart        string          `json:"objektart"`
	Ort              string          `json:"ort"`
	Rooms            string          `json:"anzahl_zimmer"`
	Area             string          `json:"wohnflaeche"`
	WarmRent         string          `json:"warmmiete"`
	Street           string          `json:"strasse"`
	HouseNumber      string          `json:"hausnummer"`
	PostalCode       string          `json:"plz"`
	RegionalAddition string          `json:"regionaler_zusatz"`
	URL              string          `json:"url"`
}

// Parser builds a listing from one object of the search.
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
	var item object
	if err := json.Unmarshal(payload, &item); err != nil {
		return domain.Listing{}, parseError("invalid_payload", "object is not valid JSON")
	}

	if strings.TrimSpace(item.Objektart) != "wohnung" {
		return domain.Listing{}, parseError("not_a_flat", "object is not a flat")
	}

	if strings.TrimSpace(item.Ort) != "Berlin" {
		return domain.Listing{}, parseError("not_berlin", "object is not in Berlin")
	}

	id, ok := objectID(item.ID)
	if !ok {
		return domain.Listing{}, parseError("missing_id", "object has no id")
	}

	rooms, err := decimal(item.Rooms)
	if err != nil || rooms <= 0 {
		return domain.Listing{}, parseError("invalid_rooms", "object has no valid room count")
	}

	price, err := germanNumber(item.WarmRent)
	if err != nil || price <= 0 {
		return domain.Listing{}, parseError("invalid_price", "object has no valid warm rent")
	}

	area, err := decimal(item.Area)
	if err != nil || area <= 0 {
		return domain.Listing{}, parseError("invalid_area", "object has no valid living space")
	}

	street := strings.Join(strings.Fields(item.Street+" "+item.HouseNumber), " ")
	postalCode := strings.TrimSpace(item.PostalCode)
	if strings.TrimSpace(item.Street) == "" || postalCode == "" {
		return domain.Listing{}, parseError("missing_address", "object has no full address")
	}

	link := strings.TrimSpace(item.URL)
	if !strings.HasPrefix(link, urlPrefix) {
		return domain.Listing{}, parseError("invalid_url", "object has no Covivio link")
	}

	address := street + ", " + postalCode + " Berlin"
	if locality := strings.TrimSpace(item.RegionalAddition); locality != "" {
		address += ", " + locality
	}

	listing := domain.Listing{RentalPeriod: "long", Rooms: rooms, PriceEUR: int(math.Round(price)), Address: address,
		URL: link, ExternalID: id, Area: &area, Localities: domain.LocalitiesFromAddress(address)}
	if err := listing.Validate(); err != nil {
		return domain.Listing{}, parseError("invalid_listing", err.Error())
	}

	return listing, nil
}

// decimal reads numbers with a decimal point, such as "1.5" and "43.85".
func decimal(text string) (float64, error) {
	value, err := strconv.ParseFloat(strings.TrimSpace(text), 64)
	if err != nil || math.IsNaN(value) || math.IsInf(value, 0) {
		return 0, strconv.ErrSyntax
	}

	return value, nil
}

// germanNumber reads numbers such as "1.203,19" and "980,00".
func germanNumber(text string) (float64, error) {
	text = strings.ReplaceAll(strings.ReplaceAll(strings.TrimSpace(text), ".", ""), ",", ".")
	return decimal(text)
}

func parseError(code, reason string) error {
	return &domain.ListingParseError{Code: code, Reason: reason}
}
