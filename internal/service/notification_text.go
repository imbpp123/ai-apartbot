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
