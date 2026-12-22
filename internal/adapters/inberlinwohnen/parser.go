package inberlinwohnen

import (
	"encoding/json"
	"errors"
	"log/slog"
	"math"
	"net/url"
	"regexp"
	"strings"

	"apartbot/internal/domain"
)

// stadtUndLandURL is the listing URL prefix that the Stadt und Land source
// writes, so both sources give the same URL for the same flat.
const stadtUndLandURL = "https://www.stadtundland.de/wohnungssuche/"

// howogeURL is the same for the HOWOGE source. The site sends the old links of
// the flat finder to it.
const howogeURL = "https://www.howoge.de/immobiliensuche/wohnungssuche/detail/"

var howogePathPattern = regexp.MustCompile(`^/wohnungen-gewerbe/wohnungssuche/detail/([0-9]+-[0-9]+-[0-9]+\.html)$`)

var postalCodePattern = regexp.MustCompile(`^[0-9]{5}$`)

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

	id := strings.TrimSpace(item.ItemID)
	if id == "" {
		return domain.Listing{}, parseError("missing_id", "offer has no item ID")
	}

	rooms, err := number(item.Details["Zimmeranzahl"], "")
	if err != nil || rooms <= 0 {
		return domain.Listing{}, parseError("invalid_rooms", "offer has no valid room count")
	}

	price, err := number(item.Details["Gesamtmiete"], "€")
	if err != nil || price < 0 {
		return domain.Listing{}, parseError("invalid_price", "offer has no valid total rent")
	}

	area, err := number(item.Details["Wohnfläche"], "m²")
	if err != nil || area <= 0 {
		return domain.Listing{}, parseError("invalid_area", "offer has no valid living space")
	}

	address, ok := berlinAddress(item.Details["Adresse"])
	if !ok {
		return domain.Listing{}, parseError("missing_address", "offer has no full address")
	}

	link, ok := listingURL(item.Link)
	if !ok {
		return domain.Listing{}, parseError("invalid_link", "offer has no valid exposé link")
	}

	listing := domain.Listing{RentalPeriod: "long", Rooms: rooms, PriceEUR: int(math.Round(price)), Address: address,
		URL: link, ExternalID: id, Area: &area, Localities: domain.LocalitiesFromAddress(address)}
	if err := listing.Validate(); err != nil {
		return domain.Listing{}, parseError("invalid_listing", err.Error())
	}

	return listing, nil
}

// berlinAddress turns "<street and number>, <postal code>, <Bezirk>" into
// "<street and number>, <postal code> Berlin". The Bezirk is dropped because
// many Bezirk names are also Ortsteil names and would win over the postal code.
func berlinAddress(text string) (string, bool) {
	parts := strings.Split(text, ",")
	for i := len(parts) - 1; i > 0; i-- {
		postalCode := strings.TrimSpace(parts[i])
		if !postalCodePattern.MatchString(postalCode) {
			continue
		}

		street := strings.Join(strings.Fields(strings.Join(parts[:i], ",")), " ")
		if street == "" {
			return "", false
		}

		return street + ", " + postalCode + " Berlin", true
	}

	return "", false
}

// listingURL checks the exposé link. A Stadt und Land, HOWOGE or GESOBAU link
// gets the form that the source of that company writes.
func listingURL(link string) (string, bool) {
	parsed, err := url.Parse(strings.TrimSpace(link))
	if err != nil || parsed.Scheme != "https" || parsed.Host == "" {
		return "", false
	}

	if match := howogePathPattern.FindStringSubmatch(parsed.Path); match != nil && parsed.Host == "www.howoge.de" {
		return howogeURL + match[1], true
	}

	if parsed.Host == "gesobau.de" || parsed.Host == "www.gesobau.de" {
		if _, link, ok := domain.GesobauObject(parsed.Query().Get("immo_ref")); ok {
			return link, true
		}

		return parsed.String(), true
	}

	if parsed.Host != "stadtundland.de" && parsed.Host != "www.stadtundland.de" {
		return parsed.String(), true
	}

	path := parsed.EscapedPath()
	last, err := url.PathUnescape(path[strings.LastIndex(path, "/")+1:])
	if err != nil || strings.TrimSpace(last) == "" {
		return "", false
	}

	return stadtUndLandURL + url.PathEscape(last), true
}

// number reads German numbers such as "1.784,15 €", "30,22 m²" and "1,0".
func number(text, unit string) (float64, error) {
	return domain.ParseGermanNumber(strings.TrimSuffix(strings.TrimSpace(text), unit))
}

func parseError(code, reason string) error {
	return &domain.ListingParseError{Code: code, Reason: reason}
}
