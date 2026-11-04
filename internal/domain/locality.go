package domain

import (
	"slices"
	"strings"
)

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

var localities = func() []string {
	var names []string
	for _, group := range districtLocalities {
		names = append(names, strings.Split(group, "|")...)
	}
	slices.Sort(names)
	return names
}()

func Localities() []string {
	return slices.Clone(localities)
}

func LocalityFromAddress(address string) string {
	var found, parent string
	for _, part := range strings.Split(address, ",") {
		name, district, valid := localityAddressPart(part)
		if !valid || district != "" && parent != "" && district != parent || name != "" && found != "" && name != found {
			return ""
		}
		if district != "" {
			parent = district
		}
		if name != "" {
			found = name
		}
	}
	return found
}

func localityAddressPart(part string) (string, string, bool) {
	part = strings.TrimPrefix(strings.ToLower(strings.Join(strings.Fields(part), " ")), "berlin-")
	base, qualifier, qualified := strings.Cut(part, " (")
	var name, parent string
	for district, group := range districtLocalities {
		if strings.EqualFold(base, district) {
			parent = district
		}
		for _, locality := range strings.Split(group, "|") {
			if strings.EqualFold(base, locality) {
				name, parent = locality, district
			}
		}
	}
	if parent == "" {
		return "", "", true
	}

	if qualified {
		if !strings.HasSuffix(qualifier, ")") || name == "" {
			return "", "", false
		}
		qualifier = strings.TrimSpace(strings.TrimSuffix(qualifier, ")"))
		if qualifier != "ortsteil" && !strings.EqualFold(qualifier, parent) {
			return "", "", false
		}
	} else if strings.EqualFold(base, parent) {
		// Shared names identify only the district without explicit locality evidence.
		name = ""
	}
	return name, parent, true
}
