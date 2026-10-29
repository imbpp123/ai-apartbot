package service

import "testing"

func TestActivationConfirmation(t *testing.T) {
	for _, tc := range []struct {
		language, input      string
		approved, recognized bool
	}{
		{"en", "YES", true, true},
		{"en", " n ", false, true},
		{"ru", " ДА ", true, true},
		{"ru", "НЕТ", false, true},
		{"ru", "y", true, true},
		{"ru", "no", false, true},
		{"de", "JA", true, true},
		{"de", " nein ", false, true},
		{"de", "yes", true, true},
		{"de", "n", false, true},
		{"ru", "да, но измени цену на 900", false, false},
		{"ru", "да нет", false, false},
		{"ru", "нет, поставь две комнаты", false, false},
		{"de", "ja, aber bis 900 Euro", false, false},
		{"en", "yes, but change price", false, false},
		{"en", "yesterday", false, false},
		{"ru", "", false, false},
		{"ru", "какие районы?", false, false},
	} {
		t.Run(tc.language+"/"+tc.input, func(t *testing.T) {
			approved, recognized := (activationText{language: tc.language}).confirmation(tc.input)
			if approved != tc.approved || recognized != tc.recognized {
				t.Fatalf("got (%v, %v), want (%v, %v)", approved, recognized, tc.approved, tc.recognized)
			}
		})
	}
}
