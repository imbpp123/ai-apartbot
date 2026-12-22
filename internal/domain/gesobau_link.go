package domain

import (
	"net/url"
	"regexp"
)

const gesobauURL = "https://www.gesobau.de/?immo_ref="

// gesobauObjectPattern matches a GESOBAU object number such as
// 10-00001-00002-1003, with or without the UUID of the offer after it.
var gesobauObjectPattern = regexp.MustCompile(`^([0-9]+(?:-[0-9]+){3})(?:-[0-9a-fA-F]{8}(?:-[0-9a-fA-F]{4}){3}-[0-9a-fA-F]{12})?$`)

// GesobauObject returns the object number without the offer UUID and the link
// to the flat. gesobau.de and inberlinwohnen.de give the same flat different
// UUIDs, so both sources use this link and a user gets the flat only once.
func GesobauObject(reference string) (number, link string, ok bool) {
	match := gesobauObjectPattern.FindStringSubmatch(reference)
	if match == nil {
		return "", "", false
	}

	return match[1], gesobauURL + url.QueryEscape(match[1]), true
}
