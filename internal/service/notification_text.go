package service

import (
	"fmt"
	"strconv"

	"apartbot/internal/domain"
)

type notificationLabels struct {
	title, period, long, short           string
	rooms, price, area, unknown, address string
	paywall, exchange                    string
}

func formatNotification(listing domain.Listing, language string) string {
	labels := notificationLabels{"New apartment", "Rental period", "long-term", "short-term", "Rooms", "Price", "Area", "not provided", "Address", "Paid provider account required", "Apartment exchange required"}
	switch language {
	case "ru":
		labels = notificationLabels{"Новое объявление", "Срок аренды", "долгосрочная", "краткосрочная", "Комнаты", "Цена", "Площадь", "не указана", "Адрес", "Требуется платный аккаунт на площадке", "Требуется обмен квартиры"}
	case "de":
		labels = notificationLabels{"Neues Wohnungsangebot", "Mietdauer", "langfristig", "kurzfristig", "Zimmer", "Preis", "Fläche", "nicht angegeben", "Adresse", "Kostenpflichtiges Anbieterkonto erforderlich", "Wohnungstausch erforderlich"}
	}
	period := labels.long
	if listing.RentalPeriod == "short" {
		period = labels.short
	}
	area := labels.unknown
	if listing.Area != nil {
		area = strconv.FormatFloat(*listing.Area, 'f', -1, 64) + " m²"
	}
	text := fmt.Sprintf("%s\n%s: %s\n%s: %s\n%s: €%d\n%s: %s\n%s: %s", labels.title, labels.period, period,
		labels.rooms, strconv.FormatFloat(listing.Rooms, 'f', -1, 64), labels.price, listing.PriceEUR, labels.area, area, labels.address, listing.Address)
	if listing.Paywall {
		text += "\n" + labels.paywall
	}
	if listing.ExchangeRequired {
		text += "\n" + labels.exchange
	}
	return text + "\n\n" + listing.URL
}

func compactNotification(listing domain.Listing, language string) (string, error) {
	return compactNotificationLimit(listing, language, 4096)
}

func compactNotificationLimit(listing domain.Listing, language string, limit int) (string, error) {
	text := formatNotification(listing, language)
	if notificationUnits(text) <= limit {
		return text, nil
	}
	address := listing.Address
	listing.Address = ""
	budget := limit - notificationUnits(formatNotification(listing, language)) - 1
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
	return formatNotification(listing, language), nil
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
