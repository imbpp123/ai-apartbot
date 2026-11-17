package service

import (
	"encoding/json"
	"strings"
	"testing"

	"apartbot/internal/domain"
)

func intPtr(n int) *int { return &n }

func stringPtr(s string) *string { return &s }

func patch(raw string) filterPatch {
	var p filterPatch
	if err := json.Unmarshal([]byte(raw), &p); err != nil {
		panic(err)
	}

	return p
}

func TestPatchValidationAndAtomicity(t *testing.T) {
	for _, raw := range []string{`{"unknown":1}`, `{"rental_period":true}`, `{"rental_period":"any"}`, `{"rooms":{}}`, `{"rooms":{"min":true}}`, `{"price":{"min":1.5}}`, `{"space":{"min":1,"extra":2}}`, `{"location":[]}`, `{"location":[null]}`, `{"location":["Berlin"]}`, `{"rooms":{"min":4,"max":2}}`, `{"rooms":{"min":2,"max":2}}`, `{"price":{"min":-1}}`, `{"rooms":2}`, `{"location":"Mitte"}`} {
		t.Run(raw, func(t *testing.T) {
			current := domain.ApartmentFilter{Price: &domain.IntRange{Max: intPtr(900)}}
			before := current.Clone()

			if _, err := applyPatch(raw, current); err == nil {
				t.Fatal("accepted invalid patch")
			}

			if !current.Equal(before) {
				t.Fatal("input changed")
			}
		})
	}

	current := domain.ApartmentFilter{Rooms: &domain.RoomFilter{Min: intPtr(1), Max: intPtr(3)}, Price: &domain.IntRange{Max: intPtr(900)}}
	updated, err := applyPatch(`{"rooms":{"min":2},"price":null,"location":["Mitte","Mitte"]}`, current)
	if err != nil {
		t.Fatal(err)
	}

	if *updated.Rooms.Min != 2 || updated.Rooms.Max != nil || updated.Price != nil || len(updated.Location) != 1 {
		t.Fatalf("bad patch: %+v", updated)
	}

	unchanged, err := applyPatch(`{}`, current)
	if err != nil || !unchanged.Equal(current) {
		t.Fatal("omitted fields changed")
	}
}

func TestRoomRangeReplacement(t *testing.T) {
	for _, tc := range []struct {
		name    string
		current *domain.RoomFilter
		patch   string
		want    *domain.RoomFilter
	}{
		{"new interval", nil, `{"rooms":{"min":2,"max":3}}`, &domain.RoomFilter{Min: intPtr(2), Max: intPtr(3)}},
		{"exact to minimum", &domain.RoomFilter{Exact: new(3.0)}, `{"rooms":{"min":2}}`, &domain.RoomFilter{Min: intPtr(2)}},
		{"exact to maximum", &domain.RoomFilter{Exact: new(3.0)}, `{"rooms":{"max":4}}`, &domain.RoomFilter{Max: intPtr(4)}},
		{"clear exact", &domain.RoomFilter{Exact: new(2.5)}, `{"rooms":null}`, nil},
		{"minimum to interval", &domain.RoomFilter{Min: intPtr(3)}, `{"rooms":{"min":2,"max":3}}`, &domain.RoomFilter{Min: intPtr(2), Max: intPtr(3)}},
		{"maximum to interval", &domain.RoomFilter{Max: intPtr(1)}, `{"rooms":{"min":2,"max":3}}`, &domain.RoomFilter{Min: intPtr(2), Max: intPtr(3)}},
		{"interval to interval", &domain.RoomFilter{Min: intPtr(1), Max: intPtr(4)}, `{"rooms":{"min":2,"max":3}}`, &domain.RoomFilter{Min: intPtr(2), Max: intPtr(3)}},
		{"legacy equal range to minimum", &domain.RoomFilter{Min: intPtr(2), Max: intPtr(2)}, `{"rooms":{"min":3}}`, &domain.RoomFilter{Min: intPtr(3)}},
		{"legacy equal range to maximum", &domain.RoomFilter{Min: intPtr(2), Max: intPtr(2)}, `{"rooms":{"max":1}}`, &domain.RoomFilter{Max: intPtr(1)}},
		{"legacy equal range to interval", &domain.RoomFilter{Min: intPtr(2), Max: intPtr(2)}, `{"rooms":{"min":1,"max":3}}`, &domain.RoomFilter{Min: intPtr(1), Max: intPtr(3)}},
		{"clear legacy equal range", &domain.RoomFilter{Min: intPtr(2), Max: intPtr(2)}, `{"rooms":null}`, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			current := domain.ApartmentFilter{
				RentalPeriod: stringPtr("long"),
				Rooms:        tc.current,
				Price:        &domain.IntRange{Max: intPtr(2000)},
				Location:     []string{"Pankow"},
			}
			before := current.Clone()
			want := current.Clone()
			want.Rooms = tc.want

			updated, err := applyPatch(tc.patch, current)
			if err != nil {
				t.Fatal(err)
			}

			if !updated.Equal(want) {
				t.Fatalf("wrong updated filter: %+v, want %+v", updated, want)
			}

			if !current.Equal(before) {
				t.Fatal("room update changed the input filter")
			}
		})
	}
}

func TestExactRoomFilter(t *testing.T) {
	for _, tc := range []struct {
		patch   string
		summary string
		rooms   float64
	}{
		{patch: `{"rooms":{"exact":2}}`, summary: "Комнаты: 2", rooms: 2},
		{patch: `{"rooms":{"exact":2.5}}`, summary: "Комнаты: 2.5", rooms: 2.5},
	} {
		t.Run(tc.patch, func(t *testing.T) {
			current, err := applyPatch(`{"rooms":{"min":2,"max":3}}`, domain.ApartmentFilter{})
			if err != nil {
				t.Fatal(err)
			}

			filter, err := applyPatch(tc.patch, current)
			if err != nil {
				t.Fatal(err)
			}

			summary := (FilterSummary{language: "ru", catalog: builtInCatalog("ru")}).Format(filter)
			if !strings.Contains(summary, "\n"+tc.summary+"\n") {
				t.Fatalf("wrong exact room summary: %s", summary)
			}

			for _, rooms := range []float64{1.5, 2, 2.5, 3} {
				listing := domain.Listing{RentalPeriod: "long", Rooms: rooms, Address: "Berlin", URL: "https://example.com/1", ExternalID: "1"}
				want := domain.NotMatched
				if rooms == tc.rooms {
					want = domain.Matched
				}

				if got := domain.MatchListing(listing, filter); got.Status != want {
					t.Errorf("listing with %v rooms: got %+v, want %s", rooms, got, want)
				}
			}
		})
	}
}

func TestSummary(t *testing.T) {
	for _, tc := range []struct {
		r    *domain.IntRange
		want string
	}{{nil, "no restrictions"}, {&domain.IntRange{Min: intPtr(2)}, "from (inclusive) 2"}, {&domain.IntRange{Max: intPtr(2)}, "less than 2"}, {&domain.IntRange{Min: intPtr(2), Max: intPtr(4)}, "from 2 inclusive to 4 exclusive"}} {
		if got := (FilterSummary{}).formatRange(tc.r); got != tc.want {
			t.Fatalf("%s != %s", got, tc.want)
		}
	}
	empty := (FilterSummary{}).Format(domain.ApartmentFilter{})
	for _, text := range []string{"Rental period: no restrictions", "Rooms: no restrictions", "Price (€/month): no restrictions", "Localities: all of Berlin", "You will receive all incoming messages."} {
		if !strings.Contains(empty, text) {
			t.Fatal(text)
		}
	}

	full := (FilterSummary{}).Format(domain.ApartmentFilter{RentalPeriod: stringPtr("long"), Location: []string{"Pankow", "Mitte"}})
	if !strings.Contains(full, "long-term") || !strings.Contains(full, "Mitte, Pankow") || strings.Contains(full, "all incoming") {
		t.Fatal(full)
	}
}

func changes(t *testing.T, raw string) domain.FilterChanges {
	t.Helper()
	changes, err := patch(raw).changes()
	if err != nil {
		t.Fatal(err)
	}

	return changes
}

func applyPatch(raw string, current domain.ApartmentFilter) (domain.ApartmentFilter, error) {
	changes, err := patch(raw).changes()
	if err != nil {
		return domain.ApartmentFilter{}, err
	}

	return changes.Apply(current)
}
