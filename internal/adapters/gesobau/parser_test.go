package gesobau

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
		"objekt_nr_extern_stringS": "10-00001-00002-1003-11111111-2222-4333-8444-555555555555",
		"ort_stringS":              "Berlin", "adresse_stringS": "Teststraße 9  A", "plz_stringS": "12629",
		"location_stringM": []string{"Marzahn-Hellersdorf/Hellersdorf"},
		"zimmer_intS":      2, "wohnflaeche_floatS": 62.96, "warmmiete_floatS": 1252.5,
	}
	if change != nil {
		change(item)
	}

	payload, err := json.Marshal(item)
	if err != nil {
		t.Fatal(err)
	}

	return Parser{}.Parse(domain.SourceMessage{ID: uuid.MustParse("00000000-0000-4000-8000-000000000001"), Payload: payload})
}

func TestParserReadsFlat(t *testing.T) {
	listing, err := parseFlat(t, nil)
	if err != nil {
		t.Fatal(err)
	}

	if listing.Rooms != 2 || listing.PriceEUR != 1253 || listing.Area == nil || *listing.Area != 62.96 || listing.RentalPeriod != "long" ||
		listing.Address != "Teststraße 9 A, 12629 Berlin" || listing.ExternalID != "10-00001-00002-1003" ||
		listing.URL != "https://www.gesobau.de/?immo_ref=10-00001-00002-1003" || listing.SourceMessageID == uuid.Nil ||
		!slices.Equal(listing.Localities, []string{"Hellersdorf"}) {
		t.Fatalf("wrong listing %+v", listing)
	}
}

func TestParserLocalities(t *testing.T) {
	postal := domain.LocalitiesFromAddress("12629 Berlin")
	for _, tc := range []struct {
		name      string
		locations any
		want      []string
	}{
		{"Ortsteil", []string{"Reinickendorf/Märkisches Viertel"}, []string{"Märkisches Viertel"}},
		{"Ortsteil named like its Bezirk", []string{"Reinickendorf/Reinickendorf"}, []string{"Reinickendorf"}},
		{"unknown Ortsteil", []string{"Pankow/Unbekannt"}, postal},
		{"only the Bezirk", []string{"Pankow"}, postal},
		{"missing", nil, postal},
	} {
		listing, err := parseFlat(t, func(item map[string]any) { item["location_stringM"] = tc.locations })
		if err != nil || !slices.Equal(listing.Localities, tc.want) {
			t.Fatalf("%s: got %v, %v, want %v", tc.name, listing.Localities, err, tc.want)
		}
	}
}

func TestParserRejectsBadFlats(t *testing.T) {
	for _, tc := range []struct {
		field string
		value any
		code  string
	}{
		{"objekt_nr_extern_stringS", "", "missing_id"},
		{"ort_stringS", "Potsdam", "not_berlin"},
		{"zimmer_intS", 0, "invalid_rooms"},
		{"warmmiete_floatS", 0, "invalid_price"},
		{"wohnflaeche_floatS", nil, "invalid_area"},
		{"adresse_stringS", " ", "missing_address"},
		{"plz_stringS", "1262", "missing_address"},
		{"zimmer_intS", "zwei", "invalid_payload"},
	} {
		_, err := parseFlat(t, func(item map[string]any) { item[tc.field] = tc.value })
		var failure *domain.ListingParseError
		if !errors.As(err, &failure) || failure.Code != tc.code {
			t.Fatalf("%s=%v: got %v, want %s", tc.field, tc.value, err, tc.code)
		}
	}
}
