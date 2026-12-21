package domain

import (
	"slices"
	"testing"
)

func TestLocalitiesFromAddress(t *testing.T) {
	for _, tc := range []struct {
		address string
		want    []string
	}{
		{"Kastanienallee 1, 10435 Berlin", []string{"Mitte", "Prenzlauer Berg"}},
		{"Kastanienallee 1, Prenzlauer Berg, 10435 Berlin", []string{"Prenzlauer Berg"}},
		{"Hauptstraße 1, Friedenau, 10827 Berlin", []string{"Friedenau"}},
		{"Werderstraße 20, 13587 Berlin", []string{"Hakenfelde", "Spandau"}},
		{"Sonnenallee 1, 12045 Berlin", []string{"Neukölln"}},
		{"Weg 1, 12043 Berlin, 13587 Berlin", []string{"Neukölln"}},
		{"Pankow, 13187 Berlin", []string{"Pankow", "Prenzlauer Berg"}},
		{"Seestraße 1, 15537 Gosen", nil},
		{"Straße 1, 10000 Berlin", nil},
		{"Straße 1, 14200 Berlin", nil},
		{"Straße 1, 104350 Berlin", nil},
		{"Straße 1, Berlin", nil},
		{"", nil},
	} {
		if got := LocalitiesFromAddress(tc.address); !slices.Equal(got, tc.want) {
			t.Errorf("%q: got %v, want %v", tc.address, got, tc.want)
		}
	}
}

func TestLocalitiesFromAddressReturnsCopy(t *testing.T) {
	got := LocalitiesFromAddress("10435 Berlin")
	got[0] = "changed"
	if LocalitiesFromAddress("10435 Berlin")[0] == "changed" {
		t.Fatal("caller changed the postal code table")
	}
}

func TestPostalLocalitiesTable(t *testing.T) {
	table := PostalLocalities()
	if len(table) < 180 {
		t.Fatalf("table has only %d postal codes", len(table))
	}

	for code, names := range table {
		if len(code) != 5 || code < "10115" || code > "14199" {
			t.Errorf("postal code %q is not a Berlin code", code)
		}

		if len(names) == 0 || !slices.IsSorted(names) || len(slices.Compact(slices.Clone(names))) != len(names) {
			t.Errorf("postal code %s has a bad list %v", code, names)
		}

		for _, name := range names {
			if !slices.Contains(localities, name) {
				t.Errorf("postal code %s has unknown Ortsteil %q", code, name)
			}
		}

		listing := Listing{RentalPeriod: "long", Rooms: 1, Address: code, URL: "u", ExternalID: "1", Localities: names}
		if err := listing.Validate(); err != nil {
			t.Errorf("postal code %s gives an invalid listing: %v", code, err)
		}
	}
}
