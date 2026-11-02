package domain

import "testing"

func TestDistrictFromAddress(t *testing.T) {
	for address, want := range map[string]string{
		"Friedrich-Wilhelm-Platz 9, Friedenau, Berlin": "Tempelhof-Schöneberg",
		"Neukölln (Ortsteil), Berlin":                  "Neukölln",
		"Friedrichshain, Berlin":                       "Friedrichshain-Kreuzberg",
		"Prenzlauer Berg, Berlin":                      "Pankow",
		"Oberschöneweide, Berlin":                      "Treptow-Köpenick",
		"Hakenfelde, Berlin":                           "Spandau",
		"Französisch Buchholz, Berlin":                 "Pankow",
		"Friedrichsfelde, Berlin":                      "Lichtenberg",
		"Malchow, Berlin":                              "Lichtenberg",
		"Stadtrandsiedlung Malchow, Berlin":            "Pankow",
		"  BERLIN-PRENZLAUER   BERG , Berlin":          "Pankow",
		"Mitte, Wedding, Berlin":                       "Mitte",
		"Neukölln, Mitte, Berlin":                      "",
		"Mitte, Berlin-Pankow, Berlin":                 "",
		"Schönefeld, Berlin":                           "",
		"Friedenauer Straße 9, Berlin":                 "",
		"Am Prenzlauer Berg 1, Berlin":                 "",
		"Berlin":                                       "",
		"":                                             "",
	} {
		t.Run(address, func(t *testing.T) {
			if got := DistrictFromAddress(address); got != want {
				t.Fatalf("district = %q, want %q", got, want)
			}
		})
	}
	for _, district := range Districts() {
		if got := DistrictFromAddress(district + ", Berlin"); got != district {
			t.Fatalf("canonical district %q became %q", district, got)
		}
	}
}
