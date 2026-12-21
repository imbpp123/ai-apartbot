package covivio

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
	var outer struct {
		Data string `json:"data"`
	}

	var inner struct {
		Objects []json.RawMessage `json:"objects"`
	}

	if err := json.Unmarshal([]byte(fixture(t)), &outer); err != nil {
		t.Fatal(err)
	}

	if err := json.Unmarshal([]byte(outer.Data), &inner); err != nil {
		t.Fatal(err)
	}

	var parsed []domain.Listing
	rejected := map[string]int{}
	for _, raw := range inner.Objects {
		listing, err := (Parser{}).Parse(domain.SourceMessage{ID: uuid.New(), Payload: raw})
		var failure *domain.ListingParseError
		if errors.As(err, &failure) {
			rejected[failure.Code]++
			continue
		}

		if err != nil {
			t.Fatal(err)
		}

		parsed = append(parsed, listing)
	}

	if len(parsed) != 10 || rejected["not_a_flat"] != 2 || rejected["not_berlin"] != 2 {
		t.Fatalf("parsed %d flats, rejected %v", len(parsed), rejected)
	}

	senior := parsed[8]
	if senior.RentalPeriod != "long" || senior.Rooms != 2 || senior.PriceEUR != 1203 || *senior.Area != 55.59 ||
		senior.Address != "Stellingdamm 7, 12555 Berlin, Köpenick" || senior.ExternalID != "2023695" ||
		senior.URL != "https://www.covivio.immo/objekt/berlin/senioren-wohnung-am-stellingdamm/" ||
		!slices.Equal(senior.Localities, []string{"Köpenick"}) {
		t.Fatalf("wrong listing: %+v", senior)
	}

	half := parsed[5]
	if half.Rooms != 1.5 || half.PriceEUR != 1013 || !slices.Equal(half.Localities, []string{"Oberschöneweide"}) {
		t.Fatalf("wrong half room listing: %+v", half)
	}
}

func validObject() map[string]any {
	return map[string]any{
		"id": 2023879, "objektart": "wohnung", "ort": "Berlin", "anzahl_zimmer": "1.5", "wohnflaeche": "43.85",
		"warmmiete": "1.203,19", "strasse": "Sonnenallee", "hausnummer": "1 a", "plz": "12045", "regionaler_zusatz": "",
		"url": "https://www.covivio.immo/objekt/berlin/test/", "title": "Test",
	}
}

func parseObject(t *testing.T, change func(map[string]any)) (domain.Listing, error) {
	t.Helper()
	item := validObject()
	change(item)
	payload, err := json.Marshal(item)
	if err != nil {
		t.Fatal(err)
	}

	return Parser{}.Parse(domain.SourceMessage{ID: uuid.New(), Payload: payload})
}

func TestParserFields(t *testing.T) {
	listing, err := parseObject(t, func(map[string]any) {})
	if err != nil || listing.Rooms != 1.5 || listing.PriceEUR != 1203 || *listing.Area != 43.85 ||
		listing.Address != "Sonnenallee 1 a, 12045 Berlin" || listing.ExternalID != "2023879" ||
		listing.URL != "https://www.covivio.immo/objekt/berlin/test/" || !slices.Equal(listing.Localities, []string{"Neukölln"}) {
		t.Fatalf("wrong listing %+v, %v", listing, err)
	}
}

func TestParserLocality(t *testing.T) {
	for _, tc := range []struct {
		addition string
		address  string
		want     []string
	}{
		{"Köpenick", "Sonnenallee 1 a, 12045 Berlin, Köpenick", []string{"Köpenick"}},
		{" ", "Sonnenallee 1 a, 12045 Berlin", []string{"Neukölln"}},
		{"Rollbergkiez", "Sonnenallee 1 a, 12045 Berlin, Rollbergkiez", []string{"Neukölln"}},
	} {
		listing, err := parseObject(t, func(item map[string]any) { item["regionaler_zusatz"] = tc.addition })
		if err != nil || listing.Address != tc.address || !slices.Equal(listing.Localities, tc.want) {
			t.Errorf("%q: got %q %v, %v", tc.addition, listing.Address, listing.Localities, err)
		}
	}
}

func TestParserRejectsBadObjects(t *testing.T) {
	set := func(field string, value any) func(map[string]any) {
		return func(item map[string]any) {
			item[field] = value
		}
	}

	for _, tc := range []struct {
		name   string
		change func(map[string]any)
		code   string
	}{
		{"parking", set("objektart", "parken"), "not_a_flat"},
		{"commercial", set("objektart", "gewerbe"), "not_a_flat"},
		{"other city", set("ort", "Essen"), "not_berlin"},
		{"no id", func(item map[string]any) { delete(item, "id") }, "missing_id"},
		{"text id", set("id", "abc"), "missing_id"},
		{"no rooms", set("anzahl_zimmer", ""), "invalid_rooms"},
		{"zero rooms", set("anzahl_zimmer", "0"), "invalid_rooms"},
		{"no price", set("warmmiete", ""), "invalid_price"},
		{"zero price", set("warmmiete", "0,00"), "invalid_price"},
		{"text price", set("warmmiete", "auf Anfrage"), "invalid_price"},
		{"no area", set("wohnflaeche", ""), "invalid_area"},
		{"no street", set("strasse", " "), "missing_address"},
		{"no postal code", set("plz", ""), "missing_address"},
		{"foreign host", set("url", "https://example.com/objekt/"), "invalid_url"},
		{"plain http", set("url", "http://www.covivio.immo/objekt/"), "invalid_url"},
		{"lookalike host", set("url", "https://www.covivio.immo.example.com/"), "invalid_url"},
		{"no url", set("url", ""), "invalid_url"},
		{"wrong type", set("anzahl_zimmer", 3), "invalid_payload"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := parseObject(t, tc.change)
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

func TestNumbers(t *testing.T) {
	for text, want := range map[string]float64{"1.5": 1.5, "43.85": 43.85, " 2 ": 2} {
		if got, err := decimal(text); err != nil || got != want {
			t.Errorf("decimal %q: got %v, %v", text, got, err)
		}
	}

	for text, want := range map[string]float64{"1.203,19": 1203.19, "980,00": 980, "15.071,00": 15071} {
		if got, err := germanNumber(text); err != nil || got != want {
			t.Errorf("German %q: got %v, %v", text, got, err)
		}
	}

	for _, text := range []string{"", "abc", "NaN", "Inf", "1,2,3"} {
		if _, err := germanNumber(text); err == nil {
			t.Errorf("%q accepted", text)
		}
	}
}

func TestParserVersion(t *testing.T) {
	if (Parser{}).Version() != "1" {
		t.Fatal("wrong version")
	}
}
