package service

import (
	"math"
	"net/url"
	"strconv"
	"strings"

	"apartbot/internal/domain"
)

type NotificationMessage struct {
	Text  string
	Links []NotificationLink
	// Bold marks the card line. Telegram sends it as a bold entity.
	Bold *TextSpan
}

// TextSpan is a part of a text in UTF-16 units, as Telegram counts them.
type TextSpan struct {
	Offset, Length int
}

type NotificationLink struct {
	Text string
	URL  string
}

func formatNotification(listing domain.Listing, language string, catalogs ...TextCatalog) string {
	c := builtInCatalog(language)
	if len(catalogs) > 0 && catalogs[0] != nil {
		c = catalogs[0]
	}

	source := domain.ListingSourceName(listing)
	card := "🏠 " + strconv.FormatFloat(listing.Rooms, 'f', -1, 64) + " " + c["nRooms"]
	if listing.Area != nil {
		card += " · " + strconv.FormatFloat(math.Round(*listing.Area), 'f', 0, 64) + " " + c["nArea"]
	}
	card += " · €" + strconv.Itoa(listing.PriceEUR)
	if source != "" {
		card += " warm"
	}
	if listing.RentalPeriod == "short" {
		card += " · " + c["nShort"]
	}

	lines := []string{card}
	if len(listing.Localities) > 0 {
		lines = append(lines, "📍 "+strings.Join(listing.Localities, ", "))
	}
	lines = append(lines, listing.Address)
	if listing.Paywall {
		lines = append(lines, "⚠️ "+c["nPaywall"])
	}
	if listing.ExchangeRequired {
		lines = append(lines, "⚠️ "+c["nExchange"])
	}
	if source != "" {
		lines = append(lines, "", "🏢 "+c["nSource"]+": "+source)
	}
	return strings.Join(lines, "\n")
}

func compactNotification(listing domain.Listing, language string, catalogs ...TextCatalog) (string, error) {
	return compactNotificationLimit(listing, language, 4096, catalogs...)
}

func compactNotificationLimit(listing domain.Listing, language string, limit int, catalogs ...TextCatalog) (string, error) {
	text := formatNotification(listing, language, catalogs...)
	if notificationUnits(text) <= limit {
		return text, nil
	}
	address := listing.Address
	listing.Address = ""
	budget := limit - notificationUnits(formatNotification(listing, language, catalogs...)) - 1
	if budget < 0 {
		return "", &DeliveryError{Code: "message_too_long"}
	}
	var prefix []rune
	for _, char := range address {
		size := 1
		if char > 0xffff {
			size = 2
		}
		if budget < size {
			break
		}
		budget -= size
		prefix = append(prefix, char)
	}
	listing.Address = string(prefix) + "…"
	return formatNotification(listing, language, catalogs...), nil
}

func notificationUnits(text string) int {
	units := 0
	for _, char := range text {
		units++
		if char > 0xffff {
			units++
		}
	}
	return units
}

func notificationLinks(listing domain.Listing, language string, catalogs ...TextCatalog) []NotificationLink {
	if strings.TrimSpace(listing.URL) == "" {
		return nil
	}

	c := builtInCatalog(language)
	if len(catalogs) > 0 && catalogs[0] != nil {
		c = catalogs[0]
	}

	links := []NotificationLink{{Text: "🔗 " + c["openListing"], URL: listing.URL}}
	address := strings.TrimSpace(listing.Address)
	if address == "" {
		return links
	}

	mapsURL := "https://www.google.com/maps/search/?api=1&query=" + url.QueryEscape(address)
	if len(mapsURL) <= 2048 {
		links = append(links, NotificationLink{Text: "🗺 " + c["openMap"], URL: mapsURL})
	}
	return links
}

// cardBold finds the first line that starts with "🏠 " and returns its span
// in UTF-16 units, without the line break.
func cardBold(text string) (offset, length int, ok bool) {
	for line := range strings.SplitSeq(text, "\n") {
		if strings.HasPrefix(line, "🏠 ") {
			return offset, notificationUnits(line), true
		}
		offset += notificationUnits(line) + 1
	}
	return 0, 0, false
}
