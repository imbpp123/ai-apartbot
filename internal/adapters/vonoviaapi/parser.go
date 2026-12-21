package vonoviaapi

import (
	"encoding/json"
	"errors"
	"log/slog"
	"math"
	"strconv"
	"strings"

	"apartbot/internal/domain"
)

type item struct {
	ID         string   `json:"wrk_id"`
	Rooms      *float64 `json:"anzahl_zimmer"`
	Area       *float64 `json:"groesse"`
	Street     string   `json:"strasse"`
	PostalCode string   `json:"plz"`
	Ort        string   `json:"ort"`
	Slug       string   `json:"slug"`
}

// Parser builds a listing from one payload of a Client of the same site.
type Parser struct {
	site Site
}

func NewParser(site Site) Parser {
	return Parser{site: site}
}

func (Parser) Version() string {
	return "1"
}

func (p Parser) Parse(message domain.SourceMessage) (domain.Listing, error) {
	listing, err := p.parse(message.Payload)
	if err != nil {
		var failure *domain.ListingParseError
		if errors.As(err, &failure) {
			slog.Error("web source offer rejected", "component", "websource", "source", p.site.Source, "message_id", message.ID, "reason", failure.Code)
		}

		return domain.Listing{}, err
	}

	listing.SourceMessageID = message.ID
	return listing, nil
}

func (p Parser) parse(data []byte) (domain.Listing, error) {
	var payload Payload
	var flat item
	if err := json.Unmarshal(data, &payload); err != nil || json.Unmarshal(payload.Item, &flat) != nil {
		return domain.Listing{}, parseError("invalid_payload", "offer is not valid JSON")
	}

	id := strings.TrimSpace(flat.ID)
	if id == "" {
		return domain.Listing{}, parseError("missing_id", "offer has no id")
	}

	if flat.Rooms == nil || *flat.Rooms <= 0 || math.IsInf(*flat.Rooms, 0) {
		return domain.Listing{}, parseError("invalid_rooms", "offer has no valid room count")
	}

	if flat.Area == nil || *flat.Area <= 0 || math.IsInf(*flat.Area, 0) {
		return domain.Listing{}, parseError("invalid_area", "offer has no valid living space")
	}

	price, err := germanNumber(payload.Warmmiete)
	if err != nil || price <= 0 {
		return domain.Listing{}, parseError("invalid_price", "offer has no valid warm rent")
	}

	street := strings.Join(strings.Fields(flat.Street), " ")
	postalCode := strings.TrimSpace(flat.PostalCode)
	if street == "" || postalCode == "" {
		return domain.Listing{}, parseError("missing_address", "offer has no full address")
	}

	ort := strings.Join(strings.Fields(flat.Ort), " ")
	if ort != "Berlin" && !strings.HasPrefix(ort, "Berlin ") {
		return domain.Listing{}, parseError("not_berlin", "offer is not in Berlin")
	}

	slug := strings.TrimSpace(flat.Slug)
	if slug == "" {
		return domain.Listing{}, parseError("missing_slug", "offer has no exposé link")
	}

	address := street + ", " + postalCode + " Berlin"
	if locality, ok := strings.CutPrefix(ort, "Berlin OT "); ok && locality != "" {
		address += ", " + locality
	}

	area := *flat.Area
	listing := domain.Listing{RentalPeriod: "long", Rooms: *flat.Rooms, PriceEUR: int(math.Round(price)), Address: address,
		URL: ExposeURL(p.site, slug), ExternalID: id, Area: &area, Localities: domain.LocalitiesFromAddress(address)}
	if err := listing.Validate(); err != nil {
		return domain.Listing{}, parseError("invalid_listing", err.Error())
	}

	return listing, nil
}

// germanNumber reads numbers such as "1.773,13", "980,00" and "1.200".
func germanNumber(text string) (float64, error) {
	text = strings.ReplaceAll(strings.ReplaceAll(strings.TrimSpace(text), ".", ""), ",", ".")
	value, err := strconv.ParseFloat(text, 64)
	if err != nil || math.IsNaN(value) || math.IsInf(value, 0) {
		return 0, strconv.ErrSyntax
	}

	return value, nil
}

func parseError(code, reason string) error {
	return &domain.ListingParseError{Code: code, Reason: reason}
}
