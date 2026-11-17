package domain

import (
	"math"
	"testing"

	"github.com/google/uuid"
)

func intPtr(n int) *int { return &n }

func stringPtr(s string) *string { return &s }

func TestFilterValidation(t *testing.T) {
	for _, tc := range []struct {
		name   string
		filter ApartmentFilter
		valid  bool
	}{
		{"empty", ApartmentFilter{}, true},
		{"long", ApartmentFilter{RentalPeriod: stringPtr("long")}, true},
		{"short", ApartmentFilter{RentalPeriod: stringPtr("short")}, true},
		{"any is null", ApartmentFilter{RentalPeriod: stringPtr("any")}, false},
		{"room min", ApartmentFilter{Rooms: &RoomFilter{Min: intPtr(1)}}, true},
		{"half a room", ApartmentFilter{Rooms: &RoomFilter{Exact: new(0.5)}}, true},
		{"zero exact count", ApartmentFilter{Rooms: &RoomFilter{Exact: new(0.0)}}, false},
		{"negative exact count", ApartmentFilter{Rooms: &RoomFilter{Exact: new(-1.5)}}, false},
		{"infinite exact count", ApartmentFilter{Rooms: &RoomFilter{Exact: new(math.Inf(1))}}, false},
		{"NaN exact count", ApartmentFilter{Rooms: &RoomFilter{Exact: new(math.NaN())}}, false},
		{"exact and min", ApartmentFilter{Rooms: &RoomFilter{Exact: new(2.5), Min: intPtr(2)}}, false},
		{"exact and max", ApartmentFilter{Rooms: &RoomFilter{Exact: new(2.5), Max: intPtr(3)}}, false},
		{"equal rooms", ApartmentFilter{Rooms: &RoomFilter{Min: intPtr(2), Max: intPtr(2)}}, false},
		{"equal price", ApartmentFilter{Price: &IntRange{Min: intPtr(100), Max: intPtr(100)}}, false},
		{"ignored equal area", ApartmentFilter{Space: &IntRange{Min: intPtr(50), Max: intPtr(50)}}, true},
		{"exact zero rooms", ApartmentFilter{Rooms: &RoomFilter{Min: intPtr(0), Max: intPtr(0)}}, false},
		{"zero rooms", ApartmentFilter{Rooms: &RoomFilter{Min: intPtr(0)}}, false},
		{"empty range", ApartmentFilter{Rooms: &RoomFilter{}}, false},
		{"reversed", ApartmentFilter{Rooms: &RoomFilter{Min: intPtr(3), Max: intPtr(2)}}, false},
		{"zero rent", ApartmentFilter{Price: &IntRange{Max: intPtr(0)}}, true},
		{"negative rent", ApartmentFilter{Price: &IntRange{Min: intPtr(-1)}}, false},
		{"ignored zero area", ApartmentFilter{Space: &IntRange{Max: intPtr(0)}}, true},
		{"localities", ApartmentFilter{Location: []string{"Neukölln", "Mitte", "Prenzlauer Berg", "Wedding", "Friedenau"}}, true},
		{"whole district", ApartmentFilter{Location: []string{"Friedrichshain-Kreuzberg"}}, false},
		{"empty localities", ApartmentFilter{Location: []string{}}, false},
		{"unknown locality", ApartmentFilter{Location: []string{"Berlin"}}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if (tc.filter.Validate() == nil) != tc.valid {
				t.Fatalf("unexpected validation for %+v", tc.filter)
			}
		})
	}
}

func TestCloneExactRooms(t *testing.T) {
	filter := ApartmentFilter{Rooms: &RoomFilter{Exact: new(2.5)}}
	clone := filter.Clone()
	*clone.Rooms.Exact = 3

	if *filter.Rooms.Exact != 2.5 || filter.Equal(clone) {
		t.Fatal("editing an exact count changed the original filter")
	}
}

func TestFilterIdentityIsSeparateFromConditions(t *testing.T) {
	first := ApartmentFilter{ID: uuid.MustParse("00000000-0000-4000-8000-000000000001")}
	second := ApartmentFilter{ID: uuid.MustParse("00000000-0000-4000-8000-000000000002")}
	if !first.Equal(second) || first.Clone().ID != first.ID {
		t.Fatal("identity changed condition equality or cloning")
	}
	second.Rooms = &RoomFilter{Min: intPtr(2)}
	if first.Equal(second) {
		t.Fatal("different conditions were ignored")
	}
}

func TestStoredAreaIsNotAFilterCondition(t *testing.T) {
	filter := ApartmentFilter{Space: &IntRange{Min: intPtr(65), Max: intPtr(65)}}
	if !filter.Equal(ApartmentFilter{}) || filter.Validate() != nil {
		t.Fatal("stored area affected filter conditions")
	}
	copy := filter.Clone()
	if copy.Space == nil || *copy.Space.Min != 65 || *copy.Space.Max != 65 {
		t.Fatal("cloning lost stored area bounds")
	}
	*copy.Space.Min = 80
	if *filter.Space.Min != 65 {
		t.Fatal("stored area bounds share data")
	}
}
