package service

import (
	"apartbot/internal/domain"
	"testing"
)

func TestCatalogValidation(t *testing.T) {
	c := builtInCatalog("en")
	if err := validateCatalog(c); err != nil {
		t.Fatal(err)
	}
	c["range"] = "between {min} and {oops}"
	if validateCatalog(c) == nil {
		t.Fatal("invalid range accepted")
	}
}

func TestCatalogNotificationButtons(t *testing.T) {
	c := builtInCatalog("en")
	c["openListing"] = "Voir l'annonce"
	links := notificationLinks(domain.Listing{URL: "https://example.com/1", Address: "Berlin"}, "fr", c)
	if len(links) != 2 || links[0].Text != "Voir l'annonce" || links[1].Text != "Google Maps" {
		t.Fatal(links)
	}
}

func TestBuiltInCatalogNotificationLayout(t *testing.T) {
	listing := domain.Listing{RentalPeriod: "long", Rooms: 3, PriceEUR: 704, Address: "Berlin", URL: "https://example.com/1"}
	for _, tc := range []struct{ language, label, body string }{
		{"ru", "Перейти", "Срок аренды: долгосрочная\nКомнаты: 3\nЦена: €704\nАдрес: Berlin"},
		{"en", "View listing", "Rental period: long-term\nRooms: 3\nPrice: €704\nAddress: Berlin"},
		{"de", "Zum Angebot", "Mietdauer: langfristig\nZimmer: 3\nPreis: €704\nAdresse: Berlin"},
	} {
		catalog := builtInCatalog(tc.language)
		if got := formatNotification(listing, tc.language, catalog); got != tc.body {
			t.Fatal("unexpected catalog body", tc.language, got)
		}
		links := notificationLinks(listing, tc.language, catalog)
		if len(links) != 2 || links[0].Text != tc.label || links[0].URL != listing.URL {
			t.Fatal("unexpected catalog action", tc.language, links)
		}
	}
}
