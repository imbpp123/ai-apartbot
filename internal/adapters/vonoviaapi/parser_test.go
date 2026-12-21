package vonoviaapi

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"

	"apartbot/internal/domain"
)

func payloadFor(t *testing.T, raw json.RawMessage, warmmiete string) []byte {
	t.Helper()
	data, err := json.Marshal(Payload{Item: raw, Warmmiete: warmmiete})
	if err != nil {
		t.Fatal(err)
	}

	return data
}

func fixtureItems(t *testing.T, name string) []json.RawMessage {
	t.Helper()
	var page listPage
	if err := json.Unmarshal([]byte(fixture(t, name)), &page); err != nil {
		t.Fatal(err)
	}

	return page.Results
}

func validItem(t *testing.T, change func(map[string]any)) json.RawMessage {
	t.Helper()
	item := map[string]any{"wrk_id": "1717640003", "strasse": "Westfälische Str. 21", "plz": "10709", "ort": "Berlin OT Wilmersdorf",
		"groesse": 55.68, "anzahl_zimmer": 2, "slug": "flat-82-1717640003", "preis": 1550.13}
	if change != nil {
		change(item)
	}

	data, err := json.Marshal(item)
	if err != nil {
		t.Fatal(err)
	}

	return data
}

func TestParserReadsRecordedVonoviaFlat(t *testing.T) {
	message := domain.SourceMessage{ID: uuid.New(), Payload: payloadFor(t, fixtureItems(t, "vonovia-list.json")[0], "1.773,13")}
	listing, err := NewParser(Vonovia).Parse(message)
	if err != nil {
		t.Fatal(err)
	}

	if listing.SourceMessageID != message.ID || listing.ExternalID != "1717640003" || listing.RentalPeriod != "long" ||
		listing.Rooms != 2 || listing.PriceEUR != 1773 || listing.Area == nil || *listing.Area != 55.68 {
		t.Fatalf("wrong listing %+v", listing)
	}

	if listing.Address != "Westfälische Str. 21, 10709 Berlin, Wilmersdorf" || !slices.Equal(listing.Localities, []string{"Wilmersdorf"}) {
		t.Fatal("wrong address", listing.Address, listing.Localities)
	}

	if listing.URL != "https://www.vonovia.de/zuhause-finden/immobilien/2-zimmer-neubauwohnung-mit-balkon-und-einbaukueche-in-wilmersdorf-82-1717640003" {
		t.Fatal("wrong url", listing.URL)
	}
}

func TestParserReadsRecordedDeutscheWohnenFlats(t *testing.T) {
	items := append(fixtureItems(t, "deutschewohnen-list-0.json"), fixtureItems(t, "deutschewohnen-list-3.json")...)
	for _, raw := range items {
		if _, err := NewParser(DeutscheWohnen).Parse(domain.SourceMessage{ID: uuid.New(), Payload: payloadFor(t, raw, "1.280,84")}); err != nil {
			t.Fatal(string(raw), err)
		}
	}

	listing, err := NewParser(DeutscheWohnen).Parse(domain.SourceMessage{ID: uuid.New(), Payload: payloadFor(t, items[0], "3.506,08")})
	if err != nil {
		t.Fatal(err)
	}

	if listing.PriceEUR != 3506 || listing.URL != "https://www.deutsche-wohnen.com/mieten/mietangebote/exklusive-neubau-penthousewohnung-mit-drei-dachterrassen-und-hochwertiger-ausstattung-89-1787280016" {
		t.Fatalf("wrong listing %+v", listing)
	}
}

func TestParserLocality(t *testing.T) {
	for _, tc := range []struct {
		name    string
		ort     string
		plz     string
		address string
		want    []string
	}{
		{"ortsteil", "Berlin OT Wilmersdorf", "10709", "Westfälische Str. 21, 10709 Berlin, Wilmersdorf", []string{"Wilmersdorf"}},
		{"district uses postal code", "Berlin OT Charlottenburg-Wilmersdorf", "10715", "Westfälische Str. 21, 10715 Berlin, Charlottenburg-Wilmersdorf", nil},
		{"plain Berlin uses postal code", "Berlin", "12109", "Westfälische Str. 21, 12109 Berlin", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			raw := validItem(t, func(item map[string]any) {
				item["ort"] = tc.ort
				item["plz"] = tc.plz
			})
			listing, err := NewParser(Vonovia).Parse(domain.SourceMessage{ID: uuid.New(), Payload: payloadFor(t, raw, "980,00")})
			if err != nil {
				t.Fatal(err)
			}

			if listing.Address != tc.address {
				t.Fatal("wrong address", listing.Address)
			}

			want := tc.want
			if want == nil {
				want = domain.LocalitiesFromAddress(tc.plz + " Berlin")
			}

			if len(listing.Localities) == 0 || !slices.Equal(listing.Localities, want) {
				t.Fatal("wrong localities", listing.Localities, want)
			}
		})
	}
}

func TestParserPrice(t *testing.T) {
	for warmmiete, want := range map[string]int{"1.773,13": 1773, "980,00": 980, "980,50": 981, "1.200": 1200} {
		listing, err := NewParser(Vonovia).Parse(domain.SourceMessage{ID: uuid.New(), Payload: payloadFor(t, validItem(t, nil), warmmiete)})
		if err != nil || listing.PriceEUR != want {
			t.Fatal(warmmiete, listing.PriceEUR, err)
		}
	}
}

func TestParserRejectsInvalidFlats(t *testing.T) {
	for _, tc := range []struct {
		name      string
		change    func(map[string]any)
		warmmiete string
		code      string
	}{
		{"missing id", func(item map[string]any) { delete(item, "wrk_id") }, "980,00", "missing_id"},
		{"missing rooms", func(item map[string]any) { delete(item, "anzahl_zimmer") }, "980,00", "invalid_rooms"},
		{"zero rooms", func(item map[string]any) { item["anzahl_zimmer"] = 0 }, "980,00", "invalid_rooms"},
		{"text rooms", func(item map[string]any) { item["anzahl_zimmer"] = "zwei" }, "980,00", "invalid_payload"},
		{"missing area", func(item map[string]any) { delete(item, "groesse") }, "980,00", "invalid_area"},
		{"missing warmmiete", nil, "", "invalid_price"},
		{"invalid warmmiete", nil, "auf Anfrage", "invalid_price"},
		{"missing street", func(item map[string]any) { item["strasse"] = " " }, "980,00", "missing_address"},
		{"missing postal code", func(item map[string]any) { delete(item, "plz") }, "980,00", "missing_address"},
		{"other city", func(item map[string]any) { item["ort"] = "Potsdam" }, "980,00", "not_berlin"},
		{"missing slug", func(item map[string]any) { item["slug"] = "" }, "980,00", "missing_slug"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			payload := payloadFor(t, validItem(t, tc.change), tc.warmmiete)
			_, err := NewParser(Vonovia).Parse(domain.SourceMessage{ID: uuid.New(), Payload: payload})
			var failure *domain.ListingParseError
			if !errors.As(err, &failure) || failure.Code != tc.code {
				t.Fatal("wrong failure", err)
			}
		})
	}

	_, err := NewParser(Vonovia).Parse(domain.SourceMessage{ID: uuid.New(), Payload: []byte("{")})
	var failure *domain.ListingParseError
	if !errors.As(err, &failure) || failure.Code != "invalid_payload" {
		t.Fatal("wrong failure", err)
	}
}

func TestParserLogsRejection(t *testing.T) {
	logs := recordLogs(t)
	_, _ = NewParser(DeutscheWohnen).Parse(domain.SourceMessage{ID: uuid.New(), Payload: payloadFor(t, validItem(t, nil), "")})
	logged := logs.level("ERROR")
	if len(logged) != 1 || !strings.Contains(logged[0], "source=deutschewohnen") || !strings.Contains(logged[0], "reason=invalid_price") ||
		strings.Contains(logged[0], "Westfälische") {
		t.Fatal("wrong log", logs.records)
	}
}
