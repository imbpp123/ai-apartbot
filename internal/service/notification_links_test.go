package service

import (
	"net/url"
	"strings"
	"testing"

	"apartbot/internal/domain"
)

func TestNotificationLinksHandleMissingAndLongAddresses(t *testing.T) {
	for _, tc := range []struct {
		name, address string
		wantMaps      bool
	}{
		{name: "missing"},
		{name: "blank", address: " \t\n"},
		{name: "district", address: "Mitte, Berlin", wantMaps: true},
		{name: "special characters", address: "  Straße 1 & 2 #3 + Berlin  ", wantMaps: true},
		{name: "URL limit", address: strings.Repeat("a", 2000), wantMaps: true},
		{name: "over URL limit", address: strings.Repeat("a", 2001)},
		{name: "encoded URL over limit", address: strings.Repeat("ß", 400)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			listing := domain.Listing{URL: "https://example.com/1", Address: tc.address}
			links := notificationLinks(listing, "en")
			if len(links) == 0 || links[0].URL != listing.URL {
				t.Fatal("listing link was lost", links)
			}
			if !tc.wantMaps {
				if len(links) != 1 {
					t.Fatal("invalid address has a map link", links)
				}
				return
			}
			if len(links) != 2 || len(links[1].URL) > 2048 {
				t.Fatal("map link is missing or too long", links)
			}
			maps, err := url.Parse(links[1].URL)
			if err != nil || maps.Query().Get("query") != strings.TrimSpace(tc.address) || len(maps.Query()) != 2 {
				t.Fatal("map link changed the address", links[1], err)
			}
		})
	}

	if links := notificationLinks(domain.Listing{Address: "Berlin"}, "en"); len(links) != 0 {
		t.Fatal("missing listing has action links", links)
	}
}
