package service

import (
	"fmt"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

type TextCatalog map[string]string

var languagePattern = regexp.MustCompile(`^[a-z]{2,3}(-[a-z0-9]{2,8})*$`)

func NormalizeLanguage(language string) (string, error) {
	language = strings.ToLower(strings.TrimSpace(language))
	if len(language) > 63 || !languagePattern.MatchString(language) {
		return "", fmt.Errorf("invalid language tag")
	}
	return language, nil
}

func builtInCatalog(language string) TextCatalog {
	n := notificationTexts(language)
	a := (activationText{language: language}).builtinMessages()
	c := TextCatalog{
		"nRooms":       n.rooms,
		"nArea":        n.area,
		"nShort":       n.short,
		"nPaywall":     n.paywall,
		"nExchange":    n.exchange,
		"nSource":      n.source,
		"period":       a.period,
		"rooms":        a.rooms,
		"price":        a.price,
		"location":     a.location,
		"unrestricted": a.unrestricted,
		"allBerlin":    a.allBerlin,
		"longTerm":     a.longTerm,
		"shortTerm":    a.shortTerm,
		"allMessages":  a.allMessages,
		"activated":    a.activated,
		"declined":     a.declined,
		"failed":       a.failed,

		"minimum": a.minimum + " {min}", "maximum": a.maximum + " {max}",
		"range":        rangeText(a.interval),
		"priceMaximum": a.priceMaximum + " {max}",
		"priceRange":   rangeText(a.priceInterval),
		"prompt":       strings.NewReplacer("["+a.yes+"/"+a.no, "[{yes}/{no}").Replace(a.prompt),
		"openListing":  n.listing,
		"openMap":      n.mapLabel,
	}
	c["userLimit"], c["globalLimit"] = limitTexts(language)
	return c
}

func rangeText(format string) string {
	return strings.Replace(strings.Replace(format, "%d", "{min}", 1), "%d", "{max}", 1)
}

type notificationLabels struct {
	rooms, area, short, paywall, exchange, source string
	listing, mapLabel                             string
}

// notificationTexts returns the built-in labels of the notification card.
func notificationTexts(language string) notificationLabels {
	switch language {
	case "ru":
		return notificationLabels{"комн.", "м²", "на короткий срок", "Требуется платный аккаунт на площадке", "Требуется обмен квартиры", "Источник", "Объявление", "Карта"}
	case "de":
		return notificationLabels{"Zi.", "m²", "befristet", "Kostenpflichtiges Anbieterkonto erforderlich", "Wohnungstausch erforderlich", "Quelle", "Angebot", "Karte"}
	default:
		return notificationLabels{"rooms", "m²", "short-term", "Paid provider account required", "Apartment exchange required", "Source", "Listing", "Map"}
	}
}

// limitTexts returns the notices for the user limit and the global limit.
func limitTexts(language string) (string, string) {
	switch language {
	case "ru":
		return "Вы достигли дневного лимита сообщений. Он сбрасывается в 00:00 по берлинскому времени. Уведомления о квартирах продолжают приходить.",
			"Бот сегодня перегружен. Пожалуйста, попробуйте завтра. Уведомления о квартирах продолжают приходить."
	case "de":
		return "Sie haben das heutige Nachrichtenlimit erreicht. Es wird um 00:00 Uhr Berliner Zeit zurückgesetzt. Wohnungsbenachrichtigungen kommen weiterhin.",
			"Der Bot ist heute überlastet. Bitte versuchen Sie es morgen noch einmal. Wohnungsbenachrichtigungen kommen weiterhin."
	default:
		return "You have reached today's message limit. It resets at 00:00 Berlin time. Apartment notifications keep coming.",
			"The bot is overloaded today. Please try again tomorrow. Apartment notifications keep coming."
	}
}

func EnglishCatalog() TextCatalog { return builtInCatalog("en") }

func validateCatalog(c TextCatalog) error {
	source := EnglishCatalog()
	if len(c) != len(source) {
		return fmt.Errorf("invalid catalog keys")
	}
	for key, original := range source {
		value, ok := c[key]
		if (key == "openListing" || key == "openMap") && notificationUnits(value) > 64 {
			return fmt.Errorf("button label too long")
		}
		if !ok || strings.TrimSpace(value) == "" || !utf8.ValidString(value) || notificationUnits(value) > 512 {
			return fmt.Errorf("invalid catalog value")
		}
		for _, char := range value {
			if unicode.IsControl(char) {
				return fmt.Errorf("control character in catalog")
			}
		}
		for _, token := range []string{"{min}", "{max}", "{yes}", "{no}"} {
			if strings.Count(value, token) != strings.Count(original, token) {
				return fmt.Errorf("invalid catalog parameter")
			}
			value = strings.ReplaceAll(value, token, "")
		}
		if strings.ContainsAny(value, "{}") {
			return fmt.Errorf("unknown catalog parameter")
		}
	}
	return nil
}
