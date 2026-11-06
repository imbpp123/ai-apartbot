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
	n := notificationLabelsFor(language)
	a := (activationText{language: language}).builtinMessages()
	c := TextCatalog{
		"n0":           n.title,
		"n1":           n.period,
		"n2":           n.long,
		"n3":           n.short,
		"n4":           n.rooms,
		"n5":           n.price,
		"n6":           n.address,
		"n7":           n.paywall,
		"n8":           n.exchange,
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
		"range":       strings.Replace(strings.Replace(a.interval, "%d", "{min}", 1), "%d", "{max}", 1),
		"prompt":      strings.NewReplacer("["+a.yes+"/"+a.no, "[{yes}/{no}").Replace(a.prompt),
		"openListing": "View listing",
	}
	if language == "ru" {
		c["openListing"] = "Перейти"
	}
	if language == "de" {
		c["openListing"] = "Zum Angebot"
	}
	return c
}

func EnglishCatalog() TextCatalog { return builtInCatalog("en") }

func validateCatalog(c TextCatalog) error {
	source := EnglishCatalog()
	if len(c) != len(source) {
		return fmt.Errorf("invalid catalog keys")
	}
	for key, original := range source {
		value, ok := c[key]
		if key == "openListing" && notificationUnits(value) > 64 {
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
