package berlinflats

import (
	"encoding/json"
	"math"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"apartbot/internal/domain"
)

var (
	messagePattern = regexp.MustCompile(`^(?:💲|\$)?\s*(?P<period>Long|Short) term(?: (?P<exchange>Tauschwohnung))?: (?P<rooms>[0-9]+(?:[.,][0-9]+)?) rooms? for €\s*(?P<price>[0-9]+) flat offering at (?P<address>.+), Berlin\.?(?: (?P<paywall>This offer is only for paywall accounts))?\s+(?P<url>https://\S+)$`)
	listingPath    = regexp.MustCompile(`^/expose/([1-9][0-9]*)/?$`)
	livingPath     = regexp.MustCompile(`^/angebot/mieten/[a-z0-9-]+/([1-9][0-9]*)/?$`)
	roomsPattern   = regexp.MustCompile(`\b([0-9]+(?:[.,][0-9]+)?)\s+Zimmer\b`)
	areaPattern    = regexp.MustCompile(`\b([0-9]+(?:[.,][0-9]+)?)\s*(?:qm\b|m²)`)
	controlPattern = regexp.MustCompile(`^(?:Rental period: (?:any|long term|short term)|Rooms: (?:any|(?:from|to) [0-9]+(?:[.,][0-9]+)?(?: to [0-9]+(?:[.,][0-9]+)?)?)|Living space: (?:any|(?:from|to) [0-9]+(?:[.,][0-9]+)? ?m²)|Advanced filters: Tauschwohnung: (?:included|excluded))$`)
)

// deactivatedText is the message after which BerlinFlatsBot sends nothing more.
const deactivatedText = "Your subscription was deactivated, send the request with /search to activate it again."

type Parser struct{}

func (Parser) Version() string {
	return "6"
}

func (Parser) Parse(message domain.SourceMessage) (domain.Listing, error) {
	text := strings.Join(strings.Fields(message.Text), " ")
	if text == deactivatedText {
		return domain.Listing{}, domain.ErrSourceDeactivated
	}
	if isServiceMessage(text) {
		return domain.Listing{}, domain.ErrNotListing
	}
	match := messagePattern.FindStringSubmatch(text)
	if match == nil {
		return domain.Listing{}, parseError("unknown_format", "message does not match the BerlinFlatsBot template")
	}

	field := func(name string) string {
		return match[messagePattern.SubexpIndex(name)]
	}

	if (strings.HasPrefix(text, "💲") || strings.HasPrefix(text, "$")) && field("paywall") == "" {
		return domain.Listing{}, parseError("ambiguous_paywall", "currency marker has no supported paywall notice")
	}

	rooms, err := strconv.ParseFloat(strings.ReplaceAll(field("rooms"), ",", "."), 64)
	if err != nil || rooms < 0.5 || rooms > 20 || math.Mod(rooms*2, 1) != 0 {
		return domain.Listing{}, parseError("invalid_rooms", "rooms must be between 0.5 and 20 in steps of 0.5")
	}
	price, err := strconv.Atoi(field("price"))
	if err != nil {
		return domain.Listing{}, parseError("invalid_price", "price must be a whole number of euros")
	}

	link, externalID, err := normalizeListingURL(field("url"))
	if err != nil {
		return domain.Listing{}, err
	}
	area, err := previewDetails(message.Payload, link, rooms)
	if err != nil {
		return domain.Listing{}, err
	}

	listing := domain.Listing{SourceMessageID: message.ID, RentalPeriod: strings.ToLower(field("period")), Rooms: rooms,
		PriceEUR: price, Address: field("address") + ", Berlin", URL: link,
		ExternalID: externalID, Area: area, Paywall: field("paywall") != "", ExchangeRequired: field("exchange") != ""}
	listing.Localities = domain.LocalitiesFromAddress(listing.Address)

	return listing, listing.Validate()
}

func previewDetails(payload []byte, expectedURL string, rooms float64) (*float64, error) {
	if len(payload) == 0 {
		return nil, nil
	}
	var envelope struct {
		Media *struct {
			Webpage *struct {
				URL         string
				Description string
			}
		}
	}
	if err := json.Unmarshal(payload, &envelope); err != nil {
		return nil, parseError("invalid_payload", "stored Telegram payload is not valid JSON")
	}
	if envelope.Media == nil || envelope.Media.Webpage == nil {
		return nil, nil
	}
	page := envelope.Media.Webpage
	link, _, err := normalizeListingURL(page.URL)
	if err != nil || link != expectedURL {
		return nil, nil
	}
	for _, match := range roomsPattern.FindAllStringSubmatch(page.Description, -1) {
		value, err := strconv.ParseFloat(strings.ReplaceAll(match[1], ",", "."), 64)
		if err != nil || value != rooms {
			return nil, parseError("conflicting_rooms", "message room count differs from the matching listing preview")
		}
	}
	matches := areaPattern.FindAllStringSubmatch(page.Description, -1)
	var area *float64
	for _, match := range matches {
		number := strings.ReplaceAll(match[1], ",", ".")
		if dot := strings.IndexByte(number, '.'); dot >= 0 && len(number)-dot-1 > 2 {
			return nil, parseError("invalid_area", "preview area must have at most two decimal places")
		}
		value, err := strconv.ParseFloat(number, 64)
		if err != nil || value <= 0 || value > 99999999.99 {
			return nil, parseError("invalid_area", "preview area is outside the supported range")
		}
		if area != nil && *area != value {
			return nil, parseError("ambiguous_area", "preview contains different area values")
		}
		area = &value
	}
	return area, nil
}

func normalizeListingURL(raw string) (string, string, error) {
	link, err := url.Parse(raw)
	if err != nil || link.Scheme != "https" || link.User != nil {
		return "", "", parseError("invalid_url", "listing URL must use a supported HTTPS host")
	}
	var match []string
	switch strings.ToLower(link.Host) {
	case "www.immobilienscout24.de", "immobilienscout24.de":
		match = listingPath.FindStringSubmatch(link.Path)
		link.Host = "www.immobilienscout24.de"
	case "www.livinginberlin.de", "livinginberlin.de":
		match = livingPath.FindStringSubmatch(link.Path)
		link.Host = "www.livinginberlin.de"
	default:
		return "", "", parseError("invalid_url", "listing URL host is not supported")
	}
	if match == nil {
		return "", "", parseError("invalid_url", "listing URL must contain a supported listing path and ID")
	}
	link.Path = strings.TrimSuffix(link.Path, "/")
	link.RawPath, link.RawQuery, link.Fragment, link.RawFragment = "", "", "", ""
	link.ForceQuery = false
	return link.String(), match[1], nil
}

func parseError(code, reason string) error {
	return &domain.ListingParseError{Code: code, Reason: reason}
}

func isServiceMessage(text string) bool {
	if strings.Contains(text, "flat offering at") || strings.Contains(text, "https://") || strings.Contains(text, "http://") {
		return false
	}
	if controlPattern.MatchString(text) || strings.HasPrefix(text, "Localities: ") {
		return true
	}
	if strings.HasPrefix(text, "This bot created to automate searching of apartments in Berlin, it will notify you when new apartment will be available.") && strings.Contains(text, "/search will setup your search preferences") {
		return true
	}
	if strings.HasPrefix(text, "This bot is fully for free, but if you wanted, feel free to buy me some coffee or beer.") {
		return true
	}
	if strings.HasPrefix(text, "Current search: Active ") || strings.HasPrefix(text, "Current search: Inactive ") || strings.HasPrefix(text, "Current search: Not Active ") {
		return strings.Contains(text, " Rental period:") && strings.Contains(text, " Rooms:") && strings.Contains(text, " Price:") && strings.Contains(text, " Localities:")
	}
	if strings.HasSuffix(text, " --- 48 hours after this message was created, it will become uneditable and you will have to call /search again") {
		for _, prefix := range []string{"Rental period: ", "Rooms: ", "Price: ", "Localities: ", "Advanced filters: "} {
			if strings.HasPrefix(text, prefix) {
				return true
			}
		}
	}
	return false
}
