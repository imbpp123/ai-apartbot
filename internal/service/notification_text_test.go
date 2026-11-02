package service

import (
	"strings"
	"testing"

	"apartbot/internal/domain"
)

func TestNotificationText(t *testing.T) {
	area := 65.25
	listing := domain.Listing{RentalPeriod: "long", Rooms: 3.5, PriceEUR: 1200, Area: &area, Address: "Friedenau, Berlin",
		URL: "https://www.immobilienscout24.de/expose/123", Paywall: true, ExchangeRequired: true}
	want := "New apartment\nRental period: long-term\nRooms: 3.5\nPrice: €1200\nArea: 65.25 m²\nAddress: Friedenau, Berlin\nPaid provider account required\nApartment exchange required\n\nhttps://www.immobilienscout24.de/expose/123"
	if got := formatNotification(listing, "en"); got != want {
		t.Fatalf("notification:\n%s", got)
	}
	if got := formatNotification(listing, "unknown"); got != want {
		t.Fatal("unsupported language has no English fallback")
	}
	listing.Area, listing.Paywall, listing.ExchangeRequired, listing.RentalPeriod = nil, false, false, "short"
	for _, tc := range []struct{ language, title, period, unknown string }{
		{"en", "New apartment", "short-term", "not provided"},
		{"ru", "Новое объявление", "краткосрочная", "не указана"},
		{"de", "Neues Wohnungsangebot", "kurzfristig", "nicht angegeben"},
	} {
		got := formatNotification(listing, tc.language)
		for _, part := range []string{tc.title, tc.period, tc.unknown, listing.Address, listing.URL} {
			if !strings.Contains(got, part) {
				t.Fatalf("%s: missing %q in %q", tc.language, part, got)
			}
		}
		if strings.Count(got, "\n") != 7 {
			t.Fatalf("%s: unexpected warning or line break: %q", tc.language, got)
		}
	}
}
