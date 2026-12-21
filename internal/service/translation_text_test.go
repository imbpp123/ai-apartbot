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
	c["openMap"] = "Carte"
	links := notificationLinks(domain.Listing{URL: "https://example.com/1", Address: "Berlin"}, "fr", c)
	if len(links) != 2 || links[0].Text != "🔗 Voir l'annonce" || links[1].Text != "🗺 Carte" {
		t.Fatal(links)
	}
}

func TestBuiltInNotificationButtons(t *testing.T) {
	listing := domain.Listing{URL: "https://example.com/1", Address: "Berlin"}
	for _, tc := range []struct{ language, listing, mapLabel string }{
		{"ru", "🔗 Объявление", "🗺 Карта"},
		{"de", "🔗 Angebot", "🗺 Karte"},
		{"en", "🔗 Listing", "🗺 Map"},
		{"fr", "🔗 Listing", "🗺 Map"},
	} {
		for _, links := range [][]NotificationLink{notificationLinks(listing, tc.language), notificationLinks(listing, tc.language, builtInCatalog(tc.language))} {
			if len(links) != 2 || links[0].Text != tc.listing || links[0].URL != listing.URL || links[1].Text != tc.mapLabel {
				t.Fatal("unexpected buttons", tc.language, links)
			}
		}
	}
}

func TestCatalogNotificationKeys(t *testing.T) {
	for _, language := range []string{"ru", "de", "en"} {
		c := builtInCatalog(language)
		for _, key := range []string{"nRooms", "nArea", "nShort", "nPaywall", "nExchange", "nSource", "openListing", "openMap"} {
			if c[key] == "" {
				t.Fatal("missing catalog key", language, key)
			}
		}
		for _, key := range []string{"n0", "n1", "n2", "n3", "n4", "n5", "n6", "n7", "n8"} {
			if _, ok := c[key]; ok {
				t.Fatal("old catalog key", language, key)
			}
		}
	}
}
