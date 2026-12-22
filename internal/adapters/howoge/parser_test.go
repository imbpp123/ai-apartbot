package howoge

import (
	"encoding/json"
	"errors"
	"slices"
	"testing"

	"github.com/google/uuid"

	"apartbot/internal/domain"
)

func validFlat() map[string]any {
	return map[string]any{"uid": 1, "title": "Teststraße 13, 13125 Berlin", "district": "Buch", "rent": 1053.5, "area": 55.25,
		"rooms": 2, "wbs": "nein", "link": "/immobiliensuche/wohnungssuche/detail/1770-10001-1.html", "notice": "Wohnung in Berlin"}
}

func parseFlat(t *testing.T, field string, value any) (domain.Listing, error) {
	t.Helper()
	item := validFlat()
	item[field] = value
	payload, err := json.Marshal(item)
	if err != nil {
		t.Fatal(err)
	}

	return Parser{}.Parse(domain.SourceMessage{ID: uuid.New(), Payload: payload})
}

func TestParserFields(t *testing.T) {
	listing, err := parseFlat(t, "uid", 2)
	if err != nil || listing.RentalPeriod != "long" || listing.Rooms != 2 || listing.PriceEUR != 1054 || *listing.Area != 55.25 ||
		listing.Address != "Teststraße 13, 13125 Berlin, Buch" || listing.ExternalID != "1770-10001-1" ||
		listing.URL != "https://www.howoge.de/immobiliensuche/wohnungssuche/detail/1770-10001-1.html" ||
		!slices.Equal(listing.Localities, []string{"Buch"}) {
		t.Fatalf("wrong listing %+v, %v", listing, err)
	}
}

func TestParserLocality(t *testing.T) {
	for _, tc := range []struct {
		title, district string
		want            []string
	}{
		{"Teststraße 1, 13053 Berlin", "Neu-Hohenschönhausen", []string{"Neu-Hohenschönhausen"}},
		{"Teststraße 1, 12045 Berlin", "", []string{"Neukölln"}},
		{"Teststraße 1, 12045 Berlin", "Rollbergkiez", []string{"Neukölln"}},
	} {
		item := validFlat()
		item["title"], item["district"] = tc.title, tc.district
		payload, _ := json.Marshal(item)
		listing, err := Parser{}.Parse(domain.SourceMessage{ID: uuid.New(), Payload: payload})
		if err != nil || !slices.Equal(listing.Localities, tc.want) {
			t.Errorf("%q, %q: got %v, %v", tc.title, tc.district, listing.Localities, err)
		}
	}
}

func TestParserRejectsBadFlats(t *testing.T) {
	for _, tc := range []struct {
		field string
		value any
		code  string
	}{
		{"title", "Beispielring 44, 16341 Panketal", "not_berlin"},
		{"title", "Teststraße 13, Berlin", "missing_address"},
		{"title", ", 13125 Berlin", "missing_address"},
		{"title", "", "missing_address"},
		{"link", "https://example.com/immobiliensuche/wohnungssuche/detail/1770-10001-1.html", "missing_id"},
		{"link", "", "missing_id"},
		{"rooms", 0, "invalid_rooms"},
		{"rent", 0, "invalid_price"},
		{"rent", nil, "invalid_price"},
		{"area", -1, "invalid_area"},
		{"rent", "auf Anfrage", "invalid_payload"},
	} {
		_, err := parseFlat(t, tc.field, tc.value)
		var failure *domain.ListingParseError
		if !errors.As(err, &failure) || failure.Code != tc.code {
			t.Errorf("%s=%v: got %v, want %s", tc.field, tc.value, err, tc.code)
		}
	}
}

func TestParserVersion(t *testing.T) {
	if (Parser{}).Version() != "1" {
		t.Fatal("wrong version")
	}
}
