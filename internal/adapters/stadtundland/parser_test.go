package stadtundland

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"

	"apartbot/internal/domain"
)

func TestParserReadsRecordedFlats(t *testing.T) {
	var parsed []domain.Listing
	for _, name := range []string{"page-0.json", "page-60.json"} {
		var page searchPage
		if err := json.Unmarshal([]byte(fixture(t, name)), &page); err != nil {
			t.Fatal(err)
		}

		for _, raw := range page.Data {
			listing, err := (Parser{}).Parse(domain.SourceMessage{ID: uuid.New(), Payload: raw})
			var failure *domain.ListingParseError
			if errors.As(err, &failure) && failure.Code == "not_a_flat" {
				continue
			}

			if err != nil {
				t.Fatal(err)
			}

			parsed = append(parsed, listing)
		}
	}

	if len(parsed) != 8 {
		t.Fatalf("parsed %d flats, want 8", len(parsed))
	}

	first := parsed[0]
	if first.RentalPeriod != "long" || first.Rooms != 3 || first.PriceEUR != 607 || *first.Area != 56.29 ||
		first.Address != "Suhler Straße 42, 12629 Berlin" || first.ExternalID != "1050/8119/00207" ||
		first.URL != "https://www.stadtundland.de/wohnungssuche/1050%2F8119%2F00207" || !slices.Equal(first.Localities, []string{"Hellersdorf"}) {
		t.Fatalf("wrong first listing: %+v", first)
	}

	if parsed[4].PriceEUR != 1725 || parsed[4].Rooms != 4 || parsed[7].PriceEUR != 1560 {
		t.Fatal("wrong German prices", parsed[4].PriceEUR, parsed[7].PriceEUR)
	}
}

func validOffer() map[string]any {
	return map[string]any{
		"address": map[string]any{"postal_code": "12045", "street": "Sonnenallee", "house_number": "1 a"},
		"details": map[string]any{"immoNumber": "1001/0001/00001", "immoType": "wohnung", "livingSpace": "60.5", "rooms": "2.50"},
		"costs":   map[string]any{"totalRent": "980,00"},
	}
}

func parseOffer(t *testing.T, change func(map[string]any)) (domain.Listing, error) {
	t.Helper()
	item := validOffer()
	change(item)
	payload, err := json.Marshal(item)
	if err != nil {
		t.Fatal(err)
	}

	return Parser{}.Parse(domain.SourceMessage{ID: uuid.New(), Payload: payload})
}

func TestParserFields(t *testing.T) {
	listing, err := parseOffer(t, func(map[string]any) {})
	if err != nil || listing.Rooms != 2.5 || listing.PriceEUR != 980 || listing.Address != "Sonnenallee 1 a, 12045 Berlin" ||
		listing.URL != "https://www.stadtundland.de/wohnungssuche/1001%2F0001%2F00001" || !slices.Equal(listing.Localities, []string{"Neukölln"}) {
		t.Fatalf("wrong listing %+v, %v", listing, err)
	}
}

func TestParserRejectsBadOffers(t *testing.T) {
	set := func(group, field string, value any) func(map[string]any) {
		return func(item map[string]any) {
			item[group].(map[string]any)[field] = value
		}
	}

	for _, tc := range []struct {
		name   string
		change func(map[string]any)
		code   string
	}{
		{"parking", set("details", "immoType", "parken"), "not_a_flat"},
		{"no number", set("details", "immoNumber", " "), "missing_id"},
		{"no rooms", set("details", "rooms", ""), "invalid_rooms"},
		{"zero rooms", set("details", "rooms", "0.00"), "invalid_rooms"},
		{"no price", set("costs", "totalRent", ""), "invalid_price"},
		{"text price", set("costs", "totalRent", "auf Anfrage"), "invalid_price"},
		{"no area", set("details", "livingSpace", ""), "invalid_area"},
		{"no street", set("address", "street", ""), "missing_address"},
		{"no postal code", set("address", "postal_code", ""), "missing_address"},
		{"wrong type", set("details", "rooms", 3), "invalid_payload"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := parseOffer(t, tc.change)
			var failure *domain.ListingParseError
			if !errors.As(err, &failure) || failure.Code != tc.code {
				t.Fatal("wrong error", err)
			}
		})
	}

	if _, err := (Parser{}).Parse(domain.SourceMessage{Payload: []byte("{")}); err == nil || !strings.Contains(err.Error(), "JSON") {
		t.Fatal("invalid JSON accepted", err)
	}
}

func TestNumber(t *testing.T) {
	for text, want := range map[string]float64{
		"1.725,35": 1725.35,
		"980,00":   980,
		"3.00":     3,
		"56.29":    56.29,
		"1.239":    1239,
		"12.345":   12345,
		" 90 ":     90,
	} {
		if got, err := number(text); err != nil || got != want {
			t.Errorf("%q: got %v, %v", text, got, err)
		}
	}

	for _, text := range []string{"", "abc", "NaN", "Inf", "1,2,3"} {
		if _, err := number(text); err == nil {
			t.Errorf("%q accepted", text)
		}
	}
}

func TestParserVersion(t *testing.T) {
	if (Parser{}).Version() == "" {
		t.Fatal("empty version")
	}
}
