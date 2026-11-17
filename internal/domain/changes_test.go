package domain

import (
	"slices"
	"testing"
)

func TestFilterChanges(t *testing.T) {
	current := ApartmentFilter{
		RentalPeriod: stringPtr("long"),
		Rooms:        &RoomFilter{Min: intPtr(1), Max: intPtr(3)},
		Price:        &IntRange{Max: intPtr(900)},
		Location:     []string{"Mitte"},
		Space:        &IntRange{Min: intPtr(40)},
	}
	before := current.Clone()
	changes := FilterChanges{
		RentalPeriod: Change[*string]{Present: true, Value: stringPtr("short")},
		Rooms:        Change[*RoomFilter]{Present: true, Value: &RoomFilter{Min: intPtr(2)}},
		Price:        Change[*IntRange]{Present: true},
		Location:     Change[[]string]{Present: true, Value: []string{"Pankow", "Pankow"}},
		Space:        Change[*IntRange]{Present: true, Value: &IntRange{Max: intPtr(80)}},
	}
	updated, err := changes.Apply(current)
	if err != nil {
		t.Fatal(err)
	}

	if *updated.RentalPeriod != "short" || *updated.Rooms.Min != 2 || updated.Rooms.Max != nil || updated.Price != nil || len(updated.Location) != 1 || *updated.Space.Max != 80 {
		t.Fatalf("wrong update: %+v", updated)
	}

	*changes.Rooms.Value.Min = 9
	changes.Location.Value[0] = "Mitte"
	if *updated.Rooms.Min != 2 || updated.Location[0] != "Pankow" || !current.Equal(before) {
		t.Fatal("changes and filters share data")
	}

	unchanged, err := (FilterChanges{}).Apply(current)
	if err != nil || !unchanged.Equal(current) {
		t.Fatal("omitted fields changed")
	}

	*unchanged.Space.Min = 50
	if *current.Space.Min != 40 {
		t.Fatal("returned filter shares data")
	}

	invalid := FilterChanges{Rooms: Change[*RoomFilter]{Present: true, Value: &RoomFilter{Min: intPtr(0)}}}
	if _, err := invalid.Apply(current); err == nil || !current.Equal(before) {
		t.Fatal("invalid update changed filter")
	}
}

func TestLocalities(t *testing.T) {
	localities := Localities()
	if len(localities) != 97 || !slices.IsSorted(localities) || len(slices.Compact(slices.Clone(localities))) != 97 {
		t.Fatal("localities must contain 97 sorted unique names")
	}
	for _, name := range []string{"Prenzlauer Berg", "Wedding", "Friedenau", "Schlachtensee", "Pankow"} {
		if !slices.Contains(localities, name) {
			t.Errorf("missing locality %q", name)
		}
	}
	for _, name := range []string{"Friedrichshain-Kreuzberg", "Tempelhof-Schöneberg"} {
		if slices.Contains(localities, name) {
			t.Errorf("whole district %q is selectable", name)
		}
	}
	localities[0] = "Invalid"
	if Localities()[0] == "Invalid" {
		t.Fatal("locality list can be changed")
	}
}
