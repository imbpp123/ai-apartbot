package domain

import (
	"regexp"
	"slices"
	"strconv"
)

var postalCodePattern = regexp.MustCompile(`(?:^|[^0-9])([0-9]{5})(?:[^0-9]|$)`)

// LocalitiesFromAddress returns the Ortsteil named in the address. Without one,
// it returns the Ortsteile of the first Berlin postal code in the address.
func LocalitiesFromAddress(address string) []string {
	if locality := LocalityFromAddress(address); locality != "" {
		return []string{locality}
	}

	for _, match := range postalCodePattern.FindAllStringSubmatch(address, -1) {
		code, err := strconv.Atoi(match[1])
		if err != nil || code < 10115 || code > 14199 {
			continue
		}

		return slices.Clone(postalLocalities[match[1]])
	}

	return nil
}

// PostalLocalities returns a copy of the generated postal code table.
func PostalLocalities() map[string][]string {
	table := make(map[string][]string, len(postalLocalities))
	for code, names := range postalLocalities {
		table[code] = slices.Clone(names)
	}

	return table
}
