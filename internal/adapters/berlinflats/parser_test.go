package berlinflats

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/gotd/td/tg"

	"apartbot/internal/domain"
)

func preview(t *testing.T, url, description string) []byte {
	t.Helper()
	payload, err := json.Marshal(&tg.Message{Media: &tg.MessageMediaWebPage{Webpage: &tg.WebPage{URL: url, Description: description}}})
	if err != nil {
		t.Fatal(err)
	}
	return payload
}

func TestScreenshotExamples(t *testing.T) {
	id := uuid.MustParse("00000000-0000-4000-8000-000000000001")
	for _, tc := range []struct {
		name, text, period, address, externalID string
		rooms                                   float64
		price                                   int
		paywall                                 bool
	}{
		{"long", "Long term: 2 rooms for €1316 flat offering at Am Maselakepark 35, Hakenfelde, Berlin.\nhttps://www.immobilienscout24.de/expose/172266257#/", "long", "Am Maselakepark 35, Hakenfelde, Berlin", "172266257", 2, 1316, false},
		{"fraction", "Long term: 3.5 rooms for €1786 flat offering at Meta-London-Str. 14, Hakenfelde, Berlin.\nhttps://www.immobilienscout24.de/expose/172266588#/", "long", "Meta-London-Str. 14, Hakenfelde, Berlin", "172266588", 3.5, 1786, false},
		{"paywall", "💲 Long term: 2 rooms for €1280 flat offering at Tiriotstraße 32, Französisch Buchholz, Berlin. This offer is only for paywall accounts\nhttps://www.immobilienscout24.de/expose/172264928#/", "long", "Tiriotstraße 32, Französisch Buchholz, Berlin", "172264928", 2, 1280, true},
		{"short", "Short term: 2 rooms for €575 flat offering at Friedrichshain, Berlin.\nhttps://www.immobilienscout24.de/expose/172198143#/", "short", "Friedrichshain, Berlin", "172198143", 2, 575, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := (Parser{}).Parse(domain.SourceMessage{ID: id, Text: tc.text})
			if err != nil || got.SourceMessageID != id || got.RentalPeriod != tc.period || got.Rooms != tc.rooms || got.PriceEUR != tc.price || got.Address != tc.address || got.ExternalID != tc.externalID || got.Paywall != tc.paywall || got.Area != nil {
				t.Fatal("wrong listing", got, err)
			}
			if got.URL != "https://www.immobilienscout24.de/expose/"+tc.externalID {
				t.Fatal("URL was not normalized", got.URL)
			}
		})
	}
}

func TestParserKeepsExactLocality(t *testing.T) {
	for address, want := range map[string]string{
		"Prenzlauer Berg":               "Prenzlauer Berg",
		"Weißensee":                     "Weißensee",
		"Pankow (Ortsteil)":             "Pankow",
		"Pankow":                        "",
		"Mitte":                         "",
		"Französisch Buchholz (Pankow)": "Französisch Buchholz",
		"Am Prenzlauer Berg 1":          "",
		"Prenzlauer Berg (Mitte)":       "",
	} {
		t.Run(address, func(t *testing.T) {
			text := "Long term: 2 rooms for €950 flat offering at " + address + ", Berlin. https://www.immobilienscout24.de/expose/123"
			listing, err := (Parser{}).Parse(domain.SourceMessage{Text: text})
			if err != nil || strings.Join(listing.Localities, ",") != want || listing.Address != address+", Berlin" {
				t.Fatal("parser changed locality or address", listing, err)
			}
		})
	}
}

func TestMalformedMessagesNeedReview(t *testing.T) {
	base := "Long term: 2 rooms for €1316 flat offering at Mitte, Berlin. https://www.immobilienscout24.de/expose/172266257#/"
	for _, tc := range []struct{ name, text, code string }{
		{"marker without notice", "💲 " + base, "ambiguous_paywall"},
		{"bot command", "Welcome! Set your search filters.", "unknown_format"},
		{"missing link", strings.Split(base, " https")[0], "unknown_format"},
		{"75 rooms", "Short term: 75 rooms for €600 flat offering at Gensinger strasse 92 92, Friedrichsfelde, Berlin. https://www.immobilienscout24.de/expose/172265184#/", "invalid_rooms"},
		{"zero rooms", strings.Replace(base, "2 rooms", "0 rooms", 1), "invalid_rooms"},
		{"unsupported fraction", strings.Replace(base, "2 rooms", "1.25 rooms", 1), "invalid_rooms"},
		{"large rooms", strings.Replace(base, "2 rooms", "20.5 rooms", 1), "invalid_rooms"},
		{"overflow price", strings.Replace(base, "1316", strings.Repeat("9", 50), 1), "invalid_price"},
		{"wrong host", strings.Replace(base, "www.immobilienscout24.de", "example.com", 1), "invalid_url"},
		{"userinfo", strings.Replace(base, "https://www.", "https://user@www.", 1), "invalid_url"},
		{"wrong path", strings.Replace(base, "/expose/", "/search/", 1), "invalid_url"},
		{"extra text", base + " extra", "unknown_format"},
		{"unknown notice", strings.Replace(base, "Berlin.", "Berlin. Please pay first.", 1), "unknown_format"},
		{"wrong city", strings.Replace(base, "Berlin.", "Hamburg.", 1), "unknown_format"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := (Parser{}).Parse(domain.SourceMessage{Text: tc.text})
			var failure *domain.ListingParseError
			if !errors.As(err, &failure) || failure.Code != tc.code || failure.Reason == "" {
				t.Fatal("wrong parse failure", err)
			}
		})
	}
}

func TestPreviewArea(t *testing.T) {
	url := "https://www.immobilienscout24.de/expose/172264928#/"
	text := "Long term: 2 rooms for €1280 flat offering at Tiriotstraße 32, Französisch Buchholz, Berlin. " + url
	for _, tc := range []struct {
		name    string
		payload []byte
		want    *float64
		code    string
	}{
		{"screen preview", preview(t, url, "Mietwohnung (Wohnung/Miete): 2 Zimmer - 55 qm - Tiriotstraße 32, 13127 Berlin, Französisch Buchholz (Pankow)"), areaPtr(55), ""},
		{"decimal", preview(t, url, "2 Zimmer - 55,5 m² - Berlin"), areaPtr(55.5), ""},
		{"photo", []byte(`{"Media":{"Photo":{}}}`), nil, ""},
		{"different listing", preview(t, "https://www.immobilienscout24.de/expose/123", "55 qm"), nil, ""},
		{"different listing rooms", preview(t, "https://www.immobilienscout24.de/expose/123", "1 Zimmer - 55 qm"), nil, ""},
		{"different host", preview(t, "https://example.com/expose/172264928", "55 qm"), nil, ""},
		{"no area", preview(t, url, "2 Zimmer in Berlin"), nil, ""},
		{"invalid JSON", []byte(`{`), nil, "invalid_payload"},
		{"area precision", preview(t, url, "55.555 qm"), nil, "invalid_area"},
		{"zero", preview(t, url, "0 qm"), nil, "invalid_area"},
		{"conflicting areas", preview(t, url, "55 qm 60 qm"), nil, "ambiguous_area"},
		{"conflicting rooms", preview(t, url, "1 Zimmer - 55 qm"), nil, "conflicting_rooms"},
		{"multiple room values", preview(t, url, "2 Zimmer - 1 Zimmer - 55 qm"), nil, "conflicting_rooms"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := (Parser{}).Parse(domain.SourceMessage{Text: text, Payload: tc.payload})
			if tc.code != "" {
				var failure *domain.ListingParseError
				if !errors.As(err, &failure) || failure.Code != tc.code {
					t.Fatal("wrong preview error", err)
				}
				return
			}
			if err != nil || (got.Area == nil) != (tc.want == nil) || got.Area != nil && *got.Area != *tc.want {
				t.Fatal("wrong preview area", got.Area, err)
			}
		})
	}
}

func TestLivingInBerlinListings(t *testing.T) {
	for _, externalID := range []string{"1157", "1686", "1818", "1918", "2030", "2255"} {
		url := "https://www.livinginberlin.de/angebot/mieten/berlin-mahlsdorf/" + externalID
		text := "Long term: 4 rooms for €1000 flat offering at Theodorstr. 64, Mahlsdorf, Berlin\n" + url
		payload := preview(t, url, "Sie besitzen eine Immobilie in oder um Berlin? Ihr professioneller Immobilienmakler.")
		listing, err := (Parser{}).Parse(domain.SourceMessage{Text: text, Payload: payload})
		if err != nil || listing.URL != url || listing.ExternalID != externalID || listing.Rooms != 4 || listing.Area != nil {
			t.Fatal("Living in Berlin listing was rejected or marketing text was used as apartment data", listing, err)
		}
	}
}

func TestListingProviderURLValidation(t *testing.T) {
	for _, tc := range []struct {
		raw, wantURL, wantID string
	}{
		{"https://livinginberlin.de/angebot/mieten/berlin-biesdorf/2255/?source=telegram#photo", "https://www.livinginberlin.de/angebot/mieten/berlin-biesdorf/2255", "2255"},
		{"https://www.immobilienscout24.de/expose/123#photo", "https://www.immobilienscout24.de/expose/123", "123"},
	} {
		got, id, err := normalizeListingURL(tc.raw)
		if err != nil || got != tc.wantURL || id != tc.wantID {
			t.Fatal("wrong listing URL", got, id, err)
		}
	}
	for _, raw := range []string{
		"http://www.livinginberlin.de/angebot/mieten/berlin-biesdorf/2255",
		"https://www.livinginberlin.de/expose/2255",
		"https://www.livinginberlin.de/angebot/mieten/berlin-biesdorf/",
		"https://www.livinginberlin.de.evil.example/angebot/mieten/berlin-biesdorf/2255",
		"https://user@www.livinginberlin.de/angebot/mieten/berlin-biesdorf/2255",
	} {
		if _, _, err := normalizeListingURL(raw); err == nil {
			t.Fatal("unsupported URL was accepted", raw)
		}
	}
}

func TestConflictingRoomsAreNotCorrected(t *testing.T) {
	url := "https://www.immobilienscout24.de/expose/120342548/"
	text := "Long term: 4 rooms for €1586 flat offering at Friedrich-Wilhelm-Platz 9, Friedenau (Schöneberg), Berlin\n" + url
	payload := preview(t, url, "Etagenwohnung (Wohnung/Miete): 3 Zimmer - 122 qm - Friedrich-Wilhelm-Platz 9, Berlin")
	listing, err := (Parser{}).Parse(domain.SourceMessage{Text: text, Payload: payload})
	var failure *domain.ListingParseError
	if !errors.As(err, &failure) || failure.Code != "conflicting_rooms" || listing.URL != "" {
		t.Fatal("conflicting data was silently selected", listing, err)
	}
}

func TestWhitespaceAndCommaRooms(t *testing.T) {
	text := "  Short term: 3,5 rooms for € 900 flat offering at Street 1,\n Mitte, Berlin.\nhttps://immobilienscout24.de/expose/123/?utm_source=telegram#/  "
	got, err := (Parser{}).Parse(domain.SourceMessage{Text: text})
	if err != nil || got.Rooms != 3.5 || got.URL != "https://www.immobilienscout24.de/expose/123" {
		t.Fatal("whitespace or decimal comma was not supported", got, err)
	}
}

func areaPtr(value float64) *float64 {
	return &value
}

func TestHistoricalListingFormats(t *testing.T) {
	for _, tc := range []struct {
		name, text string
		exchange   bool
	}{
		{"no period", "Long term: 4 rooms for €851 flat offering at Elsa-Brandström-Straße 93, Pankow (Pankow), Berlin\nhttps://www.immobilienscout24.de/expose/118347617/", false},
		{"exchange", "Long term Tauschwohnung: 2 rooms for €620 flat offering at Neukölln (Ortsteil), Berlin.\nhttps://www.immobilienscout24.de/expose/172261251#/", true},
		{"exchange no period", "Long term Tauschwohnung: 2.5 rooms for €810 flat offering at Alt-Treptow, Berlin\nhttps://www.immobilienscout24.de/expose/172261493#/", true},
		{"paywall no period", "💲 Long term: 2 rooms for €1280 flat offering at Mitte, Berlin This offer is only for paywall accounts\nhttps://www.immobilienscout24.de/expose/123/", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			listing, err := (Parser{}).Parse(domain.SourceMessage{Text: tc.text})
			if err != nil || listing.ExchangeRequired != tc.exchange || !strings.HasSuffix(listing.Address, ", Berlin") {
				t.Fatal("historical listing was rejected or lost its exchange flag", listing, err)
			}
		})
	}
}

func TestKnownServiceMessagesAreNotListings(t *testing.T) {
	for _, text := range []string{
		"This bot created to automate searching of apartments in Berlin, it will notify you when new apartment will be available.\n/search will setup your search preferences, with command /stop you can deactivate it.",
		"Current search: Active\nRental period: long term\nRooms: from 4\nPrice: to €1200\nLocalities: any",
		"Rooms: from 4\n---\n48 hours after this message was created, it will become uneditable and you will have to call /search again",
		"Rental period: any",
		"Advanced filters:\nTauschwohnung: included\nSkipped resources: none\n---\n48 hours after this message was created, it will become uneditable and you will have to call /search again",
		"Current search: Not Active\nRental period: long term\nRooms: from 4\nPrice: to €2700\nLiving space: from 80m²\nLocalities: Marzahn-Hellersdorf (Biesdorf)",
		"Localities:\nMarzahn-Hellersdorf (Biesdorf, Kaulsdorf, Mahlsdorf)",
		"Living space: from 80m²",
		"Advanced filters:\nTauschwohnung: excluded",
		"Advanced filters:\nTauschwohnung: included",
		"This bot is fully for free, but if you wanted, feel free to buy me some coffee or beer.\nFor any useful feedback, write to @example_author",
		"Your subscription was deactivated, send the request with /search to activate it again.",
	} {
		if _, err := (Parser{}).Parse(domain.SourceMessage{Text: text}); !errors.Is(err, domain.ErrNotListing) {
			t.Fatal("known service text was treated as a failed listing", text, err)
		}
	}
}

func TestUnknownMessagesStillNeedReview(t *testing.T) {
	for _, text := range []string{
		"Hello, some new problems with scanning immobilienscout24 were found. Will try to fix it asap.",
		"Dear subscribers, time for a short advertisement! #ads",
		"Rooms: from 4 https://www.immobilienscout24.de/expose/123/",
		"Localities: Mitte flat offering at Mitte, Berlin",
		"Long term Tauschwohnung: broken listing",
	} {
		_, err := (Parser{}).Parse(domain.SourceMessage{Text: text})
		var failure *domain.ListingParseError
		if !errors.As(err, &failure) || failure.Code != "unknown_format" {
			t.Fatal("unknown message was silently ignored", text, err)
		}
	}
}

func TestParserUsesPostalCodeWithoutOrtsteil(t *testing.T) {
	for address, want := range map[string]string{
		"Sonnenallee 1, 12045":                     "Neukölln",
		"Kastanienallee 1, 10435":                  "Mitte,Prenzlauer Berg",
		"Kastanienallee 1, Prenzlauer Berg, 10435": "Prenzlauer Berg",
		"Musterweg 1, 99999":                       "",
	} {
		text := "Long term: 2 rooms for €950 flat offering at " + address + ", Berlin. https://www.immobilienscout24.de/expose/123"
		listing, err := (Parser{}).Parse(domain.SourceMessage{Text: text})
		if err != nil || strings.Join(listing.Localities, ",") != want {
			t.Errorf("%s: got %v, want %s, error %v", address, listing.Localities, want, err)
		}
	}
}

func TestParserReportsDeactivation(t *testing.T) {
	_, err := (Parser{}).Parse(domain.SourceMessage{Text: deactivatedText})
	if !errors.Is(err, domain.ErrSourceDeactivated) || !errors.Is(err, domain.ErrNotListing) {
		t.Fatal("deactivation was not recognized", err)
	}
}
