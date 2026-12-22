package domain

import (
	"math"
	"regexp"
	"strconv"
	"strings"
)

var thousandsPattern = regexp.MustCompile(`^[0-9]{1,3}(\.[0-9]{3})+$`)

// ParseGermanNumber reads numbers such as "1.203,19", "1.203", "980,00" and "2.5".
func ParseGermanNumber(text string) (float64, error) {
	text = strings.TrimSpace(text)
	switch {
	case strings.Contains(text, ","):
		text = strings.ReplaceAll(strings.ReplaceAll(text, ".", ""), ",", ".")
	case thousandsPattern.MatchString(text):
		text = strings.ReplaceAll(text, ".", "")
	}

	value, err := strconv.ParseFloat(text, 64)
	if err != nil || math.IsNaN(value) || math.IsInf(value, 0) {
		return 0, strconv.ErrSyntax
	}

	return value, nil
}
