package gewobag

import (
	"encoding/json"
	"errors"
	"slices"
	"testing"

	"github.com/google/uuid"

	"apartbot/internal/domain"
)

func validOffer() offerPayload {
	return offerPayload{ID: "0100-1", Link: "https://www.gewobag.de/fuer-mietinteressentinnen/mietangebote/0100-1/",
		Locality: "Haselhorst", Address: "Daumstr. 54, 13599 Berlin/Spandau", Size: "2 Zimmer | 58,63 m²", Rent: "ab 967,41€"}
}

func parseOffer(t *testing.T, offer offerPayload) (domain.Listing, error) {
	t.Helper()
	payload, err := json.Marshal(offer)
	if err != nil {
		t.Fatal(err)
	}

	return Parser{}.Parse(domain.SourceMessage{ID: uuid.New(), Payload: payload})
}

func TestParseRecordedFlats(t *testing.T) {
	var got []domain.Listing
	for _, name := range []string{"page-1.html", "page-5.html"} {
		page, err := readPage(fixture(t, name))
		if err != nil || page.pages != 5 {
			t.Fatal(name, page.pages, err)
		}

		for _, item := range page.items {
			listing, err := parseOffer(t, item)
			if err != nil {
				t.Fatal(item.ID, err)
			}

			got = append(got, listing)
		}
	}

	const prefix = "https://www.gewobag.de/fuer-mietinteressentinnen/mietangebote/"
	want := []struct {
		id, address, locality string
		rooms, area           float64
		price                 int
	}{
		{"0100-01032-1201-0289", "Langer-See-Str. 8, 13599 Berlin", "Haselhorst", 3, 84.89, 1696},
		{"6011-31045-0103-0044", "Moderlieschenstr. 14, 13599 Berlin", "Siemensstadt", 4, 89.05, 1362},
		{"7100-73800-0201-0044", "Falkentaler Steig 51, 13467 Berlin", "Hermsdorf", 1, 30.8, 576},
		{"0100-01122-0101-0001", "Groenerstr. 3, 13585 Berlin", "Spandau", 1, 48.25, 1147},
	}
	if len(got) != len(want) {
		t.Fatal("wrong number of flats", len(got))
	}

	for i, w := range want {
		listing := got[i]
		// The URL has no last slash, like the link on inberlinwohnen.de.
		if listing.ExternalID != w.id || listing.URL != prefix+w.id || listing.Address != w.address || !slices.Equal(listing.Localities, []string{w.locality}) ||
			listing.Rooms != w.rooms || *listing.Area != w.area || listing.PriceEUR != w.price || listing.RentalPeriod != "long" || listing.SourceMessageID == uuid.Nil {
			t.Errorf("wrong listing %+v, want %+v", listing, w)
		}
	}
}

func TestParseVariants(t *testing.T) {
	offer := validOffer()
	offer.Size = "1,5 Zimmer | 1.040 m²"
	offer.Rent = "967,41 €"
	offer.Address = "Haus A, Daumstr. 54, 13599 Berlin"
	listing, err := parseOffer(t, offer)
	if err != nil || listing.Rooms != 1.5 || *listing.Area != 1040 || listing.PriceEUR != 967 || listing.Address != offer.Address {
		t.Fatalf("%+v %v", listing, err)
	}
}

func TestParseLocalityFallsBackToPostalCode(t *testing.T) {
	for _, name := range []string{"", "Neues Gartenfeld"} {
		offer := validOffer()
		offer.Locality = name
		offer.Address = "Groenerstr. 3, 13585 Berlin/Spandau"
		listing, err := parseOffer(t, offer)
		if err != nil || !slices.Equal(listing.Localities, []string{"Falkenhagener Feld", "Hakenfelde", "Spandau"}) {
			t.Fatal(name, listing.Localities, err)
		}
	}
}

func TestParseFailures(t *testing.T) {
	for _, tc := range []struct {
		code   string
		change func(*offerPayload)
	}{
		{"missing_id", func(o *offerPayload) { o.ID = "" }},
		{"invalid_rooms", func(o *offerPayload) { o.Size = "" }},
		{"invalid_rooms", func(o *offerPayload) { o.Size = "0 Zimmer | 50 m²" }},
		{"invalid_area", func(o *offerPayload) { o.Size = "2 Zimmer" }},
		{"invalid_area", func(o *offerPayload) { o.Size = "2 Zimmer | 0 m²" }},
		{"invalid_price", func(o *offerPayload) { o.Rent = "auf Anfrage" }},
		{"invalid_price", func(o *offerPayload) { o.Rent = "ab 0,00€" }},
		{"missing_address", func(o *offerPayload) { o.Address = "13599 Berlin/Spandau" }},
		{"missing_address", func(o *offerPayload) { o.Address = "Teststr. 1, 14467 Potsdam" }},
		{"invalid_url", func(o *offerPayload) { o.Link = "https://example.com/mietangebote/0100-1/" }},
	} {
		offer := validOffer()
		tc.change(&offer)
		_, err := parseOffer(t, offer)
		var failure *domain.ListingParseError
		if !errors.As(err, &failure) || failure.Code != tc.code {
			t.Errorf("%+v: got %v, want %s", offer, err, tc.code)
		}
	}

	_, err := Parser{}.Parse(domain.SourceMessage{Payload: []byte("{")})
	var failure *domain.ListingParseError
	if !errors.As(err, &failure) || failure.Code != "invalid_payload" {
		t.Error("invalid JSON accepted", err)
	}
}
