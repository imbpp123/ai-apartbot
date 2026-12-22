package domain

import (
	"net/url"
	"strings"
)

const inBerlinWohnen = "inberlinwohnen"

// webSourceNames maps the parser of a web source to the name that
// notifications show. Telegram sources show no name.
var webSourceNames = map[string]string{
	"stadtundland":   "Stadt und Land",
	"covivio":        "Covivio",
	"vonovia":        "Vonovia",
	"deutschewohnen": "Deutsche Wohnen",
	inBerlinWohnen:   "inberlinwohnen.de",
	"gewobag":        "Gewobag",
	"howoge":         "HOWOGE",
	"berlinovo":      "berlinovo",
	"degewo":         "degewo",
	"gesobau":        "GESOBAU",
	"wbm":            "WBM",
}

// inBerlinWohnenCompanies maps the exposé host of an inberlinwohnen.de flat,
// without "www.", to its housing company.
var inBerlinWohnenCompanies = map[string]string{
	"berlinovo.de":    "berlinovo",
	"degewo.de":       "degewo",
	"gesobau.de":      "GESOBAU",
	"gewobag.de":      "Gewobag",
	"howoge.de":       "HOWOGE",
	"stadtundland.de": "Stadt und Land",
	"wbm.de":          "WBM",
}

// SourceName returns the display name of a web source parser, or "".
func SourceName(parser string) string {
	return webSourceNames[parser]
}

// ListingSourceName returns the name that a notification shows for a
// listing. An inberlinwohnen.de flat shows its company, for example
// "degewo (inberlinwohnen.de)"; other listings show SourceName.
func ListingSourceName(listing Listing) string {
	name := SourceName(listing.Parser)
	if listing.Parser != inBerlinWohnen {
		return name
	}

	parsed, err := url.Parse(listing.URL)
	if err != nil {
		return name
	}

	company, ok := inBerlinWohnenCompanies[strings.TrimPrefix(strings.ToLower(parsed.Hostname()), "www.")]
	if !ok {
		return name
	}

	return company + " (" + name + ")"
}
