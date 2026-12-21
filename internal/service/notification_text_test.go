package service

import (
	"strings"
	"testing"
	"unicode/utf8"

	"apartbot/internal/domain"
)

func webListing() domain.Listing {
	area := 34.0
	return domain.Listing{RentalPeriod: "long", Rooms: 1, PriceEUR: 468, Area: &area, Address: "Jenaer Straße 54, 12627 Berlin",
		Localities: []string{"Hellersdorf"}, URL: "https://example.com/1", Parser: "stadtundland"}
}

func TestNotificationSpecExample(t *testing.T) {
	want := "🏠 1 комн. · 34 м² · €468 warm\n📍 Hellersdorf\nJenaer Straße 54, 12627 Berlin\n\n🏢 Источник: Stadt und Land"
	if got := formatNotification(webListing(), "ru"); got != want {
		t.Fatalf("notification:\n%s", got)
	}
}

func TestNotificationLanguages(t *testing.T) {
	for _, tc := range []struct{ language, want string }{
		{"de", "🏠 1 Zi. · 34 m² · €468 warm\n📍 Hellersdorf\nJenaer Straße 54, 12627 Berlin\n\n🏢 Quelle: Stadt und Land"},
		{"en", "🏠 1 rooms · 34 m² · €468 warm\n📍 Hellersdorf\nJenaer Straße 54, 12627 Berlin\n\n🏢 Source: Stadt und Land"},
		{"unknown", "🏠 1 rooms · 34 m² · €468 warm\n📍 Hellersdorf\nJenaer Straße 54, 12627 Berlin\n\n🏢 Source: Stadt und Land"},
	} {
		if got := formatNotification(webListing(), tc.language); got != tc.want {
			t.Fatalf("%s:\n%s", tc.language, got)
		}
		if got := formatNotification(webListing(), tc.language, builtInCatalog(tc.language)); got != tc.want {
			t.Fatalf("%s catalog:\n%s", tc.language, got)
		}
	}
}

func TestNotificationTelegramListing(t *testing.T) {
	listing := webListing()
	listing.Parser = "berlinflatsbot"
	want := "🏠 1 комн. · 34 м² · €468\n📍 Hellersdorf\nJenaer Straße 54, 12627 Berlin"
	if got := formatNotification(listing, "ru"); got != want {
		t.Fatalf("Telegram listing:\n%s", got)
	}
}

func TestNotificationAreaAndLocalities(t *testing.T) {
	listing := webListing()
	listing.Area = nil
	listing.Localities = nil
	want := "🏠 1 комн. · €468 warm\nJenaer Straße 54, 12627 Berlin\n\n🏢 Источник: Stadt und Land"
	if got := formatNotification(listing, "ru"); got != want {
		t.Fatalf("no area, no localities:\n%s", got)
	}

	area := 34.6
	listing.Area = &area
	listing.Localities = []string{"Hellersdorf", "Marzahn"}
	got := formatNotification(listing, "ru")
	if !strings.HasPrefix(got, "🏠 1 комн. · 35 м² · €468 warm\n📍 Hellersdorf, Marzahn\n") {
		t.Fatalf("rounded area or joined localities:\n%s", got)
	}
	if *listing.Area != area {
		t.Fatal("formatting changed the listing area")
	}
}

func TestNotificationRentalPeriod(t *testing.T) {
	listing := webListing()
	listing.Rooms = 2.5
	listing.RentalPeriod = "short"
	for _, tc := range []struct{ language, want string }{
		{"ru", "🏠 2.5 комн. · 34 м² · €468 warm · на короткий срок\n"},
		{"de", "🏠 2.5 Zi. · 34 m² · €468 warm · befristet\n"},
		{"en", "🏠 2.5 rooms · 34 m² · €468 warm · short-term\n"},
	} {
		if got := formatNotification(listing, tc.language); !strings.HasPrefix(got, tc.want) {
			t.Fatalf("%s short-term:\n%s", tc.language, got)
		}
	}

	listing.RentalPeriod = "long"
	if got := formatNotification(listing, "ru"); !strings.HasPrefix(got, "🏠 2.5 комн. · 34 м² · €468 warm\n") {
		t.Fatalf("long-term shows a period:\n%s", got)
	}
}

func TestNotificationWarnings(t *testing.T) {
	listing := webListing()
	listing.Paywall = true
	listing.ExchangeRequired = true
	want := "🏠 1 комн. · 34 м² · €468 warm\n📍 Hellersdorf\nJenaer Straße 54, 12627 Berlin\n" +
		"⚠️ Требуется платный аккаунт на площадке\n⚠️ Требуется обмен квартиры\n\n🏢 Источник: Stadt und Land"
	if got := formatNotification(listing, "ru"); got != want {
		t.Fatalf("warnings:\n%s", got)
	}
}

func TestNotificationInBerlinWohnenSource(t *testing.T) {
	listing := webListing()
	listing.Parser = "inberlinwohnen"
	listing.URL = "https://www.degewo.de/de/properties/W1100-22215-0023-0402.html"
	got := formatNotification(listing, "en")
	if !strings.HasPrefix(got, "🏠 1 rooms · 34 m² · €468 warm\n") || !strings.HasSuffix(got, "\n\n🏢 Source: degewo (inberlinwohnen.de)") {
		t.Fatalf("inberlinwohnen.de listing:\n%s", got)
	}
}

func TestCompactNotificationCutsOnlyAddress(t *testing.T) {
	listing := webListing()
	listing.Paywall = true
	listing.ExchangeRequired = true
	listing.Address = strings.Repeat("😀", 4096)
	text, err := compactNotification(listing, "ru")
	if err != nil || !utf8.ValidString(text) || notificationUnits(text) > 4096 || strings.Contains(text, listing.URL) {
		t.Fatal("compact notification is invalid or too long", err)
	}
	for _, part := range []string{"🏠 1 комн. · 34 м² · €468 warm\n📍 Hellersdorf\n", "…\n⚠️ Требуется платный аккаунт на площадке\n⚠️ Требуется обмен квартиры\n\n🏢 Источник: Stadt und Land"} {
		if !strings.Contains(text, part) {
			t.Fatalf("compact notification lost %q", part)
		}
	}

	listing.Address = "Mitte, Berlin"
	if text, err := compactNotification(listing, "ru"); err != nil || text != formatNotification(listing, "ru") {
		t.Fatal("short notification changed", err)
	}

	before := formatNotification(listing, "ru")
	listing.URL = strings.Repeat("x", 4097)
	if got, err := compactNotification(listing, "ru"); err != nil || got != before {
		t.Fatal("URL changed the text budget", err)
	}

	if _, err := compactNotificationLimit(listing, "ru", 1); err == nil {
		t.Fatal("oversized fixed fields were accepted")
	}
}

func TestCardBold(t *testing.T) {
	listing := formatNotification(webListing(), "ru")
	card := "🏠 1 комн. · 34 м² · €468 warm"
	for _, tc := range []struct {
		name, text     string
		offset, length int
		ok             bool
	}{
		{"listing", listing, 0, notificationUnits(card), true},
		{"acceptance", "Приёмочный тест #1\nРезультат: matched\n\n" + listing, notificationUnits("Приёмочный тест #1\nРезультат: matched\n\n"), notificationUnits(card), true},
		{"no card", "Приёмочный тест #1\nРезультат: ignored", 0, 0, false},
		{"card in address", card + "\n🏠 other\n🏠 next", 0, notificationUnits(card), true},
	} {
		offset, length, ok := cardBold(tc.text)
		if offset != tc.offset || length != tc.length || ok != tc.ok {
			t.Fatal(tc.name, offset, length, ok)
		}
	}

	if _, length, _ := cardBold("🏠 1 rooms · €1"); length != 15 {
		t.Fatal("emoji must count as two UTF-16 units", length)
	}
}
