package berlinovo

import (
	"encoding/json"
	"errors"
	"slices"
	"testing"

	"github.com/google/uuid"

	"apartbot/internal/domain"
)

func parseFlat(t *testing.T, change func(map[string]any)) (domain.Listing, error) {
	t.Helper()
	item := map[string]any{
		"url": "/wohnung-id/1111-2222-3", "basic_total_rent": "597.52", "basic_net_area": "53.99", "basic_rooms": "1.5",
		"location_address": "Beispielstr. 1\n12619 Berlin\nDeutschland", "filter_territorial_entity": "Berlin (Bezirk Marzahn-Hellersdorf)",
	}
	change(item)
	payload, err := json.Marshal(item)
	if err != nil {
		t.Fatal(err)
	}

	return Parser{}.Parse(domain.SourceMessage{ID: uuid.New(), Payload: payload})
}

func TestParserFields(t *testing.T) {
	listing, err := parseFlat(t, func(map[string]any) {})
	if err != nil || listing.RentalPeriod != "long" || listing.Rooms != 1.5 || listing.PriceEUR != 598 || *listing.Area != 53.99 ||
		listing.Address != "Beispielstr. 1, 12619 Berlin" || listing.URL != "https://www.berlinovo.de/de/wohnung-id/1111-2222-3" ||
		listing.ExternalID != "/wohnung-id/1111-2222-3" || listing.SourceMessageID == uuid.Nil ||
		!slices.Equal(listing.Localities, domain.LocalitiesFromAddress("12619 Berlin")) || len(listing.Localities) == 0 {
		t.Fatalf("wrong listing %+v, %v", listing, err)
	}
}

func TestParserAcceptsWholeNumbers(t *testing.T) {
	listing, err := parseFlat(t, func(item map[string]any) {
		item["basic_total_rent"] = "1070"
		item["basic_rooms"] = "3"
	})
	if err != nil || listing.PriceEUR != 1070 || listing.Rooms != 3 {
		t.Fatalf("wrong listing %+v, %v", listing, err)
	}
}

func TestParserRejectsBadFlats(t *testing.T) {
	for _, tc := range []struct {
		name  string
		field string
		value any
		code  string
	}{
		{"no path", "url", "", "missing_id"},
		{"other host", "url", "//example.com/x", "missing_id"},
		{"no rooms", "basic_rooms", "", "invalid_rooms"},
		{"no price", "basic_total_rent", "", "invalid_price"},
		{"zero price", "basic_total_rent", "0", "invalid_price"},
		{"text price", "basic_total_rent", "auf Anfrage", "invalid_price"},
		{"not a number", "basic_total_rent", "NaN", "invalid_price"},
		{"no area", "basic_net_area", "", "invalid_area"},
		{"no address", "location_address", "", "missing_address"},
		{"no street", "location_address", "\n12619 Berlin\nDeutschland", "missing_address"},
		{"no postal code", "location_address", "Beispielstr. 1\nBerlin\nDeutschland", "missing_address"},
		{"other city", "location_address", "Beispielstr. 1\n14467 Potsdam\nDeutschland", "missing_address"},
		{"wrong type", "basic_rooms", 3, "invalid_payload"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := parseFlat(t, func(item map[string]any) { item[tc.field] = tc.value })
			var failure *domain.ListingParseError
			if !errors.As(err, &failure) || failure.Code != tc.code {
				t.Fatal("wrong error", err)
			}
		})
	}
}

func TestParserVersion(t *testing.T) {
	if (Parser{}).Version() != "1" {
		t.Fatal("wrong version")
	}
}
