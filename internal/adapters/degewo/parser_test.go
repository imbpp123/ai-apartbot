package degewo

import (
	"encoding/json"
	"errors"
	"slices"
	"testing"

	"github.com/google/uuid"

	"apartbot/internal/domain"
)

func validPayload() offerPayload {
	return offerPayload{ID: marzahn, Details: map[string]string{"Warmmiete": "1.436,63 €", "Zimmer": "2,5", "m²": "64,08"},
		Address: "Musterpromenade 1, 12679 Berlin", Link: "https://www.degewo.de/de/properties/W1400-10000-0001-0101.html"}
}

func parsePayload(t *testing.T, payload offerPayload) (domain.Listing, error) {
	t.Helper()
	data, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}

	return Parser{}.Parse(domain.SourceMessage{ID: uuid.New(), Payload: data})
}

func TestParse(t *testing.T) {
	listing, err := parsePayload(t, validPayload())
	if err != nil {
		t.Fatal(err)
	}

	if listing.SourceMessageID == uuid.Nil || listing.RentalPeriod != "long" || listing.Rooms != 2.5 || listing.PriceEUR != 1437 || *listing.Area != 64.08 ||
		listing.ExternalID != marzahn || listing.Address != "Musterpromenade 1, 12679 Berlin" ||
		listing.URL != "https://www.degewo.de/de/properties/W1400-10000-0001-0101.html" || !slices.Equal(listing.Localities, []string{"Marzahn"}) {
		t.Fatalf("wrong listing %+v", listing)
	}
}

func TestParseErrors(t *testing.T) {
	for want, change := range map[string]func(*offerPayload){
		"missing_id":      func(p *offerPayload) { p.ID = "" },
		"invalid_rooms":   func(p *offerPayload) { delete(p.Details, "Zimmer") },
		"invalid_price":   func(p *offerPayload) { p.Details["Warmmiete"] = "auf Anfrage" },
		"invalid_area":    func(p *offerPayload) { p.Details["m²"] = "0" },
		"missing_address": func(p *offerPayload) { p.Address = "Musterallee 3, 14612 Falkensee" },
		"invalid_link":    func(p *offerPayload) { p.Link = "https://example.com/" },
	} {
		payload := validPayload()
		change(&payload)
		_, err := parsePayload(t, payload)
		var failure *domain.ListingParseError
		if !errors.As(err, &failure) || failure.Code != want {
			t.Fatalf("%s: got %v", want, err)
		}
	}

	if _, err := (Parser{}).Parse(domain.SourceMessage{Payload: []byte("{")}); err == nil {
		t.Fatal("invalid JSON must fail")
	}
}
