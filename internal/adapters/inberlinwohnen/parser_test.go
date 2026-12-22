package inberlinwohnen

import (
	"encoding/json"
	"errors"
	"slices"
	"testing"

	"github.com/google/uuid"

	"apartbot/internal/domain"
)

func TestParserReadsRecordedFlats(t *testing.T) {
	var parsed []domain.Listing
	for _, name := range []string{"page-1.html", "page-2.html", "page-51.html"} {
		page, err := readPage(fixture(t, name))
		if err != nil {
			t.Fatal(err)
		}

		for _, item := range page.items {
			payload, err := json.Marshal(item)
			if err != nil {
				t.Fatal(err)
			}

			messageID := uuid.New()
			listing, err := (Parser{}).Parse(domain.SourceMessage{ID: messageID, Payload: payload})
			if err != nil {
				t.Fatal(name, item.ItemID, err)
			}

			if listing.SourceMessageID != messageID {
				t.Fatal("source message ID not set")
			}

			parsed = append(parsed, listing)
		}
	}

	if len(parsed) != 6 {
		t.Fatalf("parsed %d flats, want 6", len(parsed))
	}

	first := parsed[0]
	if first.RentalPeriod != "long" || first.Rooms != 1 || first.PriceEUR != 394 || *first.Area != 30.22 ||
		first.Address != "Gartenfelder Straße 47A, 13599 Berlin" || first.ExternalID != "25698" ||
		first.URL != "https://www.degewo.de/de/properties/W1100-22215-0023-0402.html" ||
		!slices.Equal(first.Localities, domain.LocalitiesFromAddress("13599 Berlin")) || slices.Contains(first.Localities, "Spandau") {
		t.Fatalf("wrong first listing: %+v", first)
	}

	howoge := parsed[2]
	if howoge.Rooms != 4 || howoge.PriceEUR != 1784 || *howoge.Area != 84 || howoge.Address != "Elli-Voigt-Straße 24, 10367 Berlin" ||
		howoge.URL != "https://www.howoge.de/immobiliensuche/wohnungssuche/detail/1770-20805-67.html" {
		t.Fatalf("wrong HOWOGE listing: %+v", howoge)
	}

	stadtUndLand := parsed[3]
	if stadtUndLand.URL != "https://www.stadtundland.de/wohnungssuche/1001%2F5128%2F00145" || stadtUndLand.ExternalID != "25670" ||
		!slices.Equal(stadtUndLand.Localities, []string{"Niederschöneweide"}) {
		t.Fatalf("wrong Stadt und Land listing: %+v", stadtUndLand)
	}

	if parsed[5].PriceEUR != 1100 || parsed[5].Address != "Alt-Britz 23, 12359 Berlin" {
		t.Fatalf("wrong last listing: %+v", parsed[5])
	}
}

func validPayload() offerPayload {
	return offerPayload{
		ItemID: "25698",
		Details: map[string]string{
			"Adresse":      "Sonnenallee 1 a, 12045, Neukölln",
			"Zimmeranzahl": "2,5",
			"Wohnfläche":   "60,50 m²",
			"Gesamtmiete":  "1.700,00 €",
		},
		Link: "https://www.gewobag.de/fuer-mietinteressentinnen/mietangebote/0100-01032-1201-0289",
	}
}

func parsePayload(t *testing.T, change func(*offerPayload)) (domain.Listing, error) {
	t.Helper()
	item := validPayload()
	change(&item)
	payload, err := json.Marshal(item)
	if err != nil {
		t.Fatal(err)
	}

	return Parser{}.Parse(domain.SourceMessage{ID: uuid.New(), Payload: payload})
}

func TestParserFields(t *testing.T) {
	listing, err := parsePayload(t, func(*offerPayload) {})
	if err != nil || listing.Rooms != 2.5 || listing.PriceEUR != 1700 || *listing.Area != 60.5 || listing.Address != "Sonnenallee 1 a, 12045 Berlin" ||
		listing.ExternalID != "25698" || listing.RentalPeriod != "long" || !slices.Equal(listing.Localities, []string{"Neukölln"}) {
		t.Fatalf("wrong listing %+v, %v", listing, err)
	}

	if (Parser{}).Version() != "1" {
		t.Fatal("wrong parser version")
	}
}

func TestParserAddress(t *testing.T) {
	for _, tc := range []struct {
		address string
		want    string
	}{
		{"Gartenfelder Straße 47A, 13599, Spandau", "Gartenfelder Straße 47A, 13599 Berlin"},
		{"  Haus B,  Pionierstraße 185 , 13589 , Spandau ", "Haus B, Pionierstraße 185, 13589 Berlin"},
		{"Alt-Britz 23, 12359", "Alt-Britz 23, 12359 Berlin"},
	} {
		listing, err := parsePayload(t, func(item *offerPayload) { item.Details["Adresse"] = tc.address })
		if err != nil || listing.Address != tc.want {
			t.Fatal("wrong address", tc.address, listing.Address, err)
		}
	}
}

func TestParserStadtUndLandLink(t *testing.T) {
	// The Stadt und Land parser writes listingURL + url.PathEscape(immoNumber):
	// for immoNumber 1001/5128/00145 that is this string.
	const stadtUndLandParserURL = "https://www.stadtundland.de/wohnungssuche/1001%2F5128%2F00145"
	for _, link := range []string{
		"https://stadtundland.de/wohnungssuche/1001%2F5128%2F00145",
		"https://www.stadtundland.de/wohnungssuche/1001%2F5128%2F00145",
	} {
		listing, err := parsePayload(t, func(item *offerPayload) { item.Link = link })
		if err != nil || listing.URL != stadtUndLandParserURL {
			t.Fatal("wrong Stadt und Land URL", link, listing.URL, err)
		}
	}
}

func TestParserGesobauLink(t *testing.T) {
	const object = "https://www.gesobau.de/?immo_ref=10-00001-00002-1003"
	for link, want := range map[string]string{
		object + "-11111111-2222-4333-8444-555555555555":       object,
		"https://gesobau.de/?immo_ref=10-00001-00002-1003":     object,
		"https://www.gesobau.de/mieten/wohnungssuche/":         "https://www.gesobau.de/mieten/wohnungssuche/",
		"https://www.gesobau.de/?immo_ref=unknown-number-form": "https://www.gesobau.de/?immo_ref=unknown-number-form",
	} {
		listing, err := parsePayload(t, func(item *offerPayload) { item.Link = link })
		if err != nil || listing.URL != want {
			t.Fatal("wrong GESOBAU URL", link, listing.URL, err)
		}
	}
}

func TestParserKeepsOtherLinks(t *testing.T) {
	// The WBM parser writes the same link.
	link := "https://www.wbm.de/wohnungen-berlin/angebote/details/?tx_openimmo_immobilie[immobilie]=50-517516/2/49"
	listing, err := parsePayload(t, func(item *offerPayload) { item.Link = link })
	if err != nil || listing.URL != link {
		t.Fatal("WBM link changed", listing.URL, err)
	}
}

func TestParserRejectsBadOffers(t *testing.T) {
	for _, tc := range []struct {
		name   string
		change func(*offerPayload)
		code   string
	}{
		{"missing id", func(item *offerPayload) { item.ItemID = " " }, "missing_id"},
		{"missing rooms", func(item *offerPayload) { delete(item.Details, "Zimmeranzahl") }, "invalid_rooms"},
		{"zero rooms", func(item *offerPayload) { item.Details["Zimmeranzahl"] = "0,0" }, "invalid_rooms"},
		{"text rooms", func(item *offerPayload) { item.Details["Zimmeranzahl"] = "zwei" }, "invalid_rooms"},
		{"missing price", func(item *offerPayload) { delete(item.Details, "Gesamtmiete") }, "invalid_price"},
		{"negative price", func(item *offerPayload) { item.Details["Gesamtmiete"] = "-5,00 €" }, "invalid_price"},
		{"missing area", func(item *offerPayload) { item.Details["Wohnfläche"] = "m²" }, "invalid_area"},
		{"missing address", func(item *offerPayload) { delete(item.Details, "Adresse") }, "missing_address"},
		{"address without postal code", func(item *offerPayload) { item.Details["Adresse"] = "Sonnenallee 1, Neukölln" }, "missing_address"},
		{"address without street", func(item *offerPayload) { item.Details["Adresse"] = " , 12045, Neukölln" }, "missing_address"},
		{"missing link", func(item *offerPayload) { item.Link = "" }, "invalid_link"},
		{"http link", func(item *offerPayload) { item.Link = "http://www.degewo.de/de/properties/x.html" }, "invalid_link"},
		{"relative link", func(item *offerPayload) { item.Link = "/wohnungsfinder" }, "invalid_link"},
		{"Stadt und Land link without number", func(item *offerPayload) { item.Link = "https://stadtundland.de/wohnungssuche/" }, "invalid_link"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := parsePayload(t, tc.change)
			var failure *domain.ListingParseError
			if !errors.As(err, &failure) || failure.Code != tc.code {
				t.Fatal("wrong error", err)
			}
		})
	}
}

func TestParserRejectsInvalidPayload(t *testing.T) {
	_, err := Parser{}.Parse(domain.SourceMessage{ID: uuid.New(), Payload: []byte("<html>")})
	var failure *domain.ListingParseError
	if !errors.As(err, &failure) || failure.Code != "invalid_payload" {
		t.Fatal("wrong error", err)
	}
}

func TestNumber(t *testing.T) {
	for _, tc := range []struct {
		text string
		unit string
		want float64
	}{
		{"1,0", "", 1},
		{"2,5", "", 2.5},
		{"1.784,15 €", "€", 1784.15},
		{"30,22 m²", "m²", 30.22},
		{"980", "", 980},
		{"1.239", "", 1239},
	} {
		if got, err := number(tc.text, tc.unit); err != nil || got != tc.want {
			t.Fatal("wrong number", tc.text, got, err)
		}
	}
}
