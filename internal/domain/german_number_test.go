package domain

import "testing"

func TestParseGermanNumber(t *testing.T) {
	for text, want := range map[string]float64{
		"1.725,35": 1725.35,
		"980,00":   980,
		"3.00":     3,
		"56.29":    56.29,
		"1.239":    1239,
		"1.203,19": 1203.19,
		"12.345":   12345,
		" 90 ":     90,
	} {
		if got, err := ParseGermanNumber(text); err != nil || got != want {
			t.Errorf("%q: got %v, %v", text, got, err)
		}
	}

	for _, text := range []string{"", "abc", "NaN", "Inf", "1,2,3"} {
		if _, err := ParseGermanNumber(text); err == nil {
			t.Errorf("%q accepted", text)
		}
	}
}
