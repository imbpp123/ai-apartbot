package service

import (
	"strings"
	"testing"
	"unicode/utf8"

	"apartbot/internal/domain"
)

func TestNotificationText(t *testing.T) {
	area := 65.25
	listing := domain.Listing{RentalPeriod: "long", Rooms: 3.5, PriceEUR: 1200, Area: &area, Address: "Friedenau, Berlin",
		URL: "https://www.immobilienscout24.de/expose/123", Paywall: true, ExchangeRequired: true}
	want := "Rental period: long-term\nRooms: 3.5\nPrice: €1200\nAddress: Friedenau, Berlin\nPaid provider account required\nApartment exchange required"
	if got := formatNotification(listing, "en"); got != want {
		t.Fatalf("notification:\n%s", got)
	}
	if got := formatNotification(listing, "unknown"); got != want {
		t.Fatal("unsupported language has no English fallback")
	}
	listing.Area, listing.Paywall, listing.ExchangeRequired, listing.RentalPeriod = nil, false, false, "short"
	for _, tc := range []struct{ language, title, period string }{
		{"en", "New apartment", "short-term"},
		{"ru", "Новое объявление", "краткосрочная"},
		{"de", "Neues Wohnungsangebot", "kurzfristig"},
	} {
		got := formatNotification(listing, tc.language)
		for _, part := range []string{tc.period, listing.Address} {
			if !strings.Contains(got, part) {
				t.Fatalf("%s: missing %q in %q", tc.language, part, got)
			}
		}
		if strings.Contains(got, tc.title) || strings.Contains(got, listing.URL) || strings.Count(got, "\n") != 3 {
			t.Fatalf("%s: unexpected warning or line break: %q", tc.language, got)
		}
	}
}

func TestCompactNotificationPreservesWarnings(t *testing.T) {
	listing := domain.Listing{RentalPeriod: "long", Rooms: 2.5, PriceEUR: 1200, Address: strings.Repeat("😀", 4096),
		URL: "https://example.com/1", Paywall: true, ExchangeRequired: true}
	text, err := compactNotification(listing, "en")
	if err != nil || !utf8.ValidString(text) || notificationUnits(text) > 4096 || strings.Contains(text, listing.URL) ||
		!strings.Contains(text, "Paid provider account required") || !strings.Contains(text, "Apartment exchange required") || !strings.Contains(text, "…") {
		t.Fatal("compact notification lost data or exceeded the limit", err)
	}
	listing.Address = "Mitte, Berlin"
	if text, err := compactNotification(listing, "en"); err != nil || text != formatNotification(listing, "en") {
		t.Fatal("short notification changed", err)
	}
	before := formatNotification(listing, "en")
	listing.URL = strings.Repeat("x", 4097)
	if got, err := compactNotification(listing, "en"); err != nil || got != before {
		t.Fatal("URL changed the text budget", err)
	}
	if _, err := compactNotificationLimit(listing, "en", 1); err == nil {
		t.Fatal("oversized fixed fields were accepted")
	}
}

func TestNotificationOmitsKnownAndUnknownArea(t *testing.T) {
	area := 65.25
	listing := domain.Listing{RentalPeriod: "long", Rooms: 2, PriceEUR: 900, Address: "Pankow, Berlin", URL: "https://example.com/1"}
	for _, language := range []string{"ru", "de", "en"} {
		listing.Area = nil
		withoutArea := formatNotification(listing, language)
		listing.Area = &area
		withArea := formatNotification(listing, language)
		if withArea != withoutArea {
			t.Fatal("known area changed notification text", language, withArea)
		}
		for _, label := range []string{"Area", "Площадь", "Fläche", "m²"} {
			if strings.Contains(withArea, label) {
				t.Fatal("notification exposed area", language, withArea)
			}
		}
		if listing.Area == nil || *listing.Area != area {
			t.Fatal("formatting removed stored listing area")
		}
	}
}

func TestNotificationSourceLine(t *testing.T) {
	listing := domain.Listing{RentalPeriod: "long", Rooms: 3, PriceEUR: 607, Address: "Suhler Straße 42, 12629 Berlin", Parser: "stadtundland"}
	for _, language := range []string{"en", "ru", "de"} {
		if got := formatNotification(listing, language); !strings.HasSuffix(got, "\nStadt und Land") {
			t.Fatalf("%s: missing source line: %q", language, got)
		}
	}

	listing.Parser = "berlinflatsbot"
	want := "Rental period: long-term\nRooms: 3\nPrice: €607\nAddress: Suhler Straße 42, 12629 Berlin"
	if got := formatNotification(listing, "en"); got != want {
		t.Fatalf("Telegram listing got a source line: %q", got)
	}

	listing.Parser = "inberlinwohnen"
	listing.URL = "https://www.degewo.de/de/properties/W1100-22215-0023-0402.html"
	if got := formatNotification(listing, "en"); !strings.HasSuffix(got, "\nAddress: Suhler Straße 42, 12629 Berlin\ndegewo (inberlinwohnen.de)") {
		t.Fatalf("inberlinwohnen.de listing without company line: %q", got)
	}

	listing.Parser = "stadtundland"
	listing.Address = strings.Repeat("x", 5000)
	got, err := compactNotification(listing, "en")
	if err != nil || !strings.HasSuffix(got, "…\nStadt und Land") {
		t.Fatal("long address cut the source line", err)
	}
}
