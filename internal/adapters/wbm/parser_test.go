package wbm

import (
	"encoding/json"
	"errors"
	"slices"
	"testing"

	"github.com/google/uuid"

	"apartbot/internal/domain"
)

func parseOffer(t *testing.T, change func(*offerPayload)) (domain.Listing, error) {
	t.Helper()
	item := offerPayload{ID: "50-100001/1/10", Address: "Teststraße 1, 12629 Berlin",
		Properties: map[string]string{"Warmmiete": "1.234,50 €", "Größe": "54,32 m²", "Zimmer": "1,5"}}
	change(&item)
	payload, err := json.Marshal(item)
	if err != nil {
		t.Fatal(err)
	}

	return Parser{}.Parse(domain.SourceMessage{ID: uuid.New(), Payload: payload})
}

func TestParserReadsFlat(t *testing.T) {
	listing, err := parseOffer(t, func(*offerPayload) {})
	if err != nil {
		t.Fatal(err)
	}

	if listing.Rooms != 1.5 || listing.PriceEUR != 1235 || *listing.Area != 54.32 || listing.Address != "Teststraße 1, 12629 Berlin" ||
		listing.ExternalID != "50-100001/1/10" || !slices.Contains(listing.Localities, "Hellersdorf") {
		t.Fatalf("wrong listing %+v", listing)
	}

	// inberlinwohnen.de links WBM flats in this form.
	if listing.URL != "https://www.wbm.de/wohnungen-berlin/angebote/details/?tx_openimmo_immobilie[immobilie]=50-100001/1/10" {
		t.Fatal("wrong URL", listing.URL)
	}
}

func TestParserRejectsBadOffers(t *testing.T) {
	for _, tc := range []struct {
		code   string
		change func(*offerPayload)
	}{
		{"missing_id", func(item *offerPayload) { item.ID = "" }},
		{"missing_id", func(item *offerPayload) { item.ID = "1&x=2" }},
		{"invalid_rooms", func(item *offerPayload) { delete(item.Properties, "Zimmer") }},
		{"invalid_price", func(item *offerPayload) { item.Properties["Warmmiete"] = "auf Anfrage" }},
		{"invalid_price", func(item *offerPayload) { item.Properties["Warmmiete"] = "0,00 €" }},
		{"invalid_area", func(item *offerPayload) { item.Properties["Größe"] = "" }},
		{"missing_address", func(item *offerPayload) { item.Address = "Berlin" }},
		{"missing_address", func(item *offerPayload) { item.Address = "Teststraße 1, 14467 Potsdam" }},
	} {
		_, err := parseOffer(t, tc.change)
		var failure *domain.ListingParseError
		if !errors.As(err, &failure) || failure.Code != tc.code {
			t.Fatal(tc.code, err)
		}
	}

	if _, err := (Parser{}).Parse(domain.SourceMessage{Payload: []byte("{")}); err == nil {
		t.Fatal("broken JSON accepted")
	}
}
