package stadtundland

import (
	"encoding/json"
	"errors"
	"log/slog"
	"math"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"apartbot/internal/domain"
)

const listingURL = "https://www.stadtundland.de/wohnungssuche/"

var thousandsPattern = regexp.MustCompile(`^[0-9]{1,3}(\.[0-9]{3})+$`)

type offer struct {
	Address struct {
		PostalCode  string `json:"postal_code"`
		Street      string `json:"street"`
		HouseNumber string `json:"house_number"`
	} `json:"address"`
	Details struct {
		ImmoNumber  string `json:"immoNumber"`
		ImmoType    string `json:"immoType"`
		LivingSpace string `json:"livingSpace"`
		Rooms       string `json:"rooms"`
	} `json:"details"`
	Costs struct {
		TotalRent string `json:"totalRent"`
	} `json:"costs"`
}

// Parser builds a listing from one offer of the search API.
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
	var item offer
	if err := json.Unmarshal(payload, &item); err != nil {
		return domain.Listing{}, parseError("invalid_payload", "offer is not valid JSON")
	}

	if item.Details.ImmoType != "wohnung" {
		return domain.Listing{}, parseError("not_a_flat", "offer is not a flat")
	}

	id := strings.TrimSpace(item.Details.ImmoNumber)
	if id == "" {
		return domain.Listing{}, parseError("missing_id", "offer has no number")
	}

	rooms, err := number(item.Details.Rooms)
	if err != nil || rooms <= 0 {
		return domain.Listing{}, parseError("invalid_rooms", "offer has no valid room count")
	}

	price, err := number(item.Costs.TotalRent)
	if err != nil || price < 0 {
		return domain.Listing{}, parseError("invalid_price", "offer has no valid total rent")
	}

	area, err := number(item.Details.LivingSpace)
	if err != nil || area <= 0 {
		return domain.Listing{}, parseError("invalid_area", "offer has no valid living space")
	}

	street := strings.Join(strings.Fields(item.Address.Street+" "+item.Address.HouseNumber), " ")
	postalCode := strings.TrimSpace(item.Address.PostalCode)
	if strings.TrimSpace(item.Address.Street) == "" || postalCode == "" {
		return domain.Listing{}, parseError("missing_address", "offer has no full address")
	}

	address := street + ", " + postalCode + " Berlin"
	listing := domain.Listing{RentalPeriod: "long", Rooms: rooms, PriceEUR: int(math.Round(price)), Address: address,
		URL: listingURL + url.PathEscape(id), ExternalID: id, Area: &area, Localities: domain.LocalitiesFromAddress(address)}
	if err := listing.Validate(); err != nil {
		return domain.Listing{}, parseError("invalid_listing", err.Error())
	}

	return listing, nil
}

// number reads "1.725,35", "980,00", "3.00", "56.29" and "1.239".
func number(text string) (float64, error) {
	text = strings.TrimSpace(text)
	switch {
	case strings.Contains(text, ","):
		text = strings.ReplaceAll(strings.ReplaceAll(text, ".", ""), ",", ".")
	case thousandsPattern.MatchString(text):
		text = strings.ReplaceAll(text, ".", "")
	}

	value, err := strconv.ParseFloat(text, 64)
	if err != nil || math.IsNaN(value) || math.IsInf(value, 0) {
		return 0, strconv.ErrSyntax
	}

	return value, nil
}

func parseError(code, reason string) error {
	return &domain.ListingParseError{Code: code, Reason: reason}
}
