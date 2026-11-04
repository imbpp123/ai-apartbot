package domain

import "testing"

func TestLocalityFromAddress(t *testing.T) {
	for address, want := range map[string]string{
		"Friedrich-Wilhelm-Platz 9, Friedenau, Berlin": "Friedenau",
		"Neukölln (Ortsteil), Berlin":                  "Neukölln",
		"Friedrichshain, Berlin":                       "Friedrichshain",
		"Prenzlauer Berg, Berlin":                      "Prenzlauer Berg",
		"Oberschöneweide, Berlin":                      "Oberschöneweide",
		"Hakenfelde, Berlin":                           "Hakenfelde",
		"Französisch Buchholz, Berlin":                 "Französisch Buchholz",
		"Friedrichsfelde, Berlin":                      "Friedrichsfelde",
		"Malchow, Berlin":                              "Malchow",
		"Stadtrandsiedlung Malchow, Berlin":            "Stadtrandsiedlung Malchow",
		"  BERLIN-PRENZLAUER   BERG , Berlin":          "Prenzlauer Berg",
		"Mitte, Wedding, Berlin":                       "Wedding",
		"Wedding, Mitte, Berlin":                       "Wedding",
		"Französisch Buchholz (Pankow), Berlin":        "Französisch Buchholz",
		"Pankow (Pankow), Berlin":                      "Pankow",
		"Berlin-Pankow (Ortsteil), Berlin":             "Pankow",
		"Pankow, Berlin":                               "",
		"Mitte, Berlin":                                "",
		"Tempelhof-Schöneberg, Berlin":                 "",
		"Prenzlauer Berg, Weißensee, Berlin":           "",
		"Prenzlauer Berg (Mitte), Berlin":              "",
		"Prenzlauer Berg, Mitte, Berlin":               "",
		"Wedding (Pankow), Berlin":                     "",
		"Wedding (unknown), Berlin":                    "",
		"Neukölln, Mitte, Berlin":                      "",
		"Mitte, Berlin-Pankow, Berlin":                 "",
		"Schönefeld, Berlin":                           "",
		"Friedenauer Straße 9, Berlin":                 "",
		"Am Prenzlauer Berg 1, Berlin":                 "",
		"Berlin":                                       "",
		"":                                             "",
	} {
		t.Run(address, func(t *testing.T) {
			if got := LocalityFromAddress(address); got != want {
				t.Fatalf("locality = %q, want %q", got, want)
			}
		})
	}
}
