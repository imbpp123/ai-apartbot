package vonoviaapi

import (
	"html"
	"regexp"
	"strings"
)

var (
	hiddenPattern    = regexp.MustCompile(`(?is)<(script|style)\b.*?</(script|style)>`)
	tagPattern       = regexp.MustCompile(`<[^>]*>`)
	warmmietePattern = regexp.MustCompile(`Warmmiete ?:? ?(\d+(?:\.\d{3})*(?:,\d{1,2})?) ?€`)
)

// Warmmiete finds the Warmmiete in an exposé page, for example "1.773,13".
// The number must follow the word directly: the page also shows
// "1.773,13 € Warmmiete 55,68 m²", where the next number is the area.
func Warmmiete(page string) (string, bool) {
	text := hiddenPattern.ReplaceAllString(page, " ")
	text = tagPattern.ReplaceAllString(text, " ")
	text = html.UnescapeString(text)
	text = strings.Join(strings.Fields(text), " ")
	match := warmmietePattern.FindStringSubmatch(text)
	if match == nil {
		return "", false
	}

	return match[1], true
}
