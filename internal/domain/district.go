package domain

import "strings"

// Localities follow the Berlin Mietspiegel district directory; see docs/architecture.md.
var districtLocalities = map[string]string{
	"Mitte":                      "Mitte|Moabit|Hansaviertel|Tiergarten|Wedding|Gesundbrunnen",
	"Friedrichshain-Kreuzberg":   "Friedrichshain|Kreuzberg",
	"Pankow":                     "Prenzlauer Berg|Weißensee|Blankenburg|Heinersdorf|Karow|Stadtrandsiedlung Malchow|Pankow|Blankenfelde|Buch|Französisch Buchholz|Niederschönhausen|Rosenthal|Wilhelmsruh",
	"Charlottenburg-Wilmersdorf": "Charlottenburg|Wilmersdorf|Schmargendorf|Grunewald|Westend|Charlottenburg-Nord|Halensee",
	"Spandau":                    "Spandau|Haselhorst|Siemensstadt|Staaken|Gatow|Kladow|Hakenfelde|Falkenhagener Feld|Wilhelmstadt",
	"Steglitz-Zehlendorf":        "Steglitz|Lichterfelde|Lankwitz|Zehlendorf|Dahlem|Nikolassee|Wannsee|Schlachtensee",
	"Tempelhof-Schöneberg":       "Schöneberg|Friedenau|Tempelhof|Mariendorf|Marienfelde|Lichtenrade",
	"Neukölln":                   "Neukölln|Britz|Buckow|Rudow|Gropiusstadt",
	"Treptow-Köpenick":           "Alt-Treptow|Plänterwald|Baumschulenweg|Johannisthal|Niederschöneweide|Altglienicke|Adlershof|Bohnsdorf|Oberschöneweide|Köpenick|Friedrichshagen|Rahnsdorf|Grünau|Müggelheim|Schmöckwitz",
	"Marzahn-Hellersdorf":        "Marzahn|Biesdorf|Kaulsdorf|Mahlsdorf|Hellersdorf",
	"Lichtenberg":                "Friedrichsfelde|Karlshorst|Lichtenberg|Falkenberg|Malchow|Wartenberg|Neu-Hohenschönhausen|Alt-Hohenschönhausen|Fennpfuhl|Rummelsburg",
	"Reinickendorf":              "Reinickendorf|Tegel|Konradshöhe|Heiligensee|Frohnau|Hermsdorf|Waidmannslust|Lübars|Wittenau|Märkisches Viertel|Borsigwalde",
}

func DistrictFromAddress(address string) string {
	var found string
	for _, part := range strings.Split(address, ",") {
		part = strings.ToLower(strings.Join(strings.Fields(part), " "))
		part = strings.TrimSuffix(part, " (ortsteil)")
		part = strings.TrimPrefix(part, "berlin-")
		for district, localities := range districtLocalities {
			known := strings.EqualFold(part, district)
			for _, locality := range strings.Split(localities, "|") {
				known = known || strings.EqualFold(part, locality)
			}
			if known {
				if found != "" && found != district {
					return ""
				}
				found = district
			}
		}
	}
	return found
}
