package domain

import (
	"math"
	"testing"
)

func matchingListing() Listing {
	area := 65.5
	return Listing{RentalPeriod: "long", Rooms: 2.5, PriceEUR: 1200, Area: &area,
		Address: "Friedenau, Berlin", Localities: []string{"Friedenau"}, URL: "https://example.com/1", ExternalID: "1"}
}

func TestMatchListing(t *testing.T) {
	for _, tc := range []struct {
		name   string
		filter ApartmentFilter
		status MatchStatus
		reason string
	}{
		{"empty filter", ApartmentFilter{}, Matched, ""},
		{"period", ApartmentFilter{RentalPeriod: stringPtr("short")}, NotMatched, "rental_period"},
		{"room interval", ApartmentFilter{Rooms: &RoomFilter{Min: intPtr(2), Max: intPtr(3)}}, Matched, ""},
		{"room below min", ApartmentFilter{Rooms: &RoomFilter{Min: intPtr(3)}}, NotMatched, "rooms"},
		{"room above max", ApartmentFilter{Rooms: &RoomFilter{Max: intPtr(2)}}, NotMatched, "rooms"},
		{"price min included", ApartmentFilter{Price: &IntRange{Min: intPtr(1200)}}, Matched, ""},
		{"price max excluded", ApartmentFilter{Price: &IntRange{Max: intPtr(1200)}}, NotMatched, "price"},
		{"price below min", ApartmentFilter{Price: &IntRange{Min: intPtr(1201)}}, NotMatched, "price"},
		{"price below max", ApartmentFilter{Price: &IntRange{Max: intPtr(1201)}}, Matched, ""},
		{"fractional area", ApartmentFilter{Space: &IntRange{Min: intPtr(65), Max: intPtr(66)}}, Matched, ""},
		{"area above max", ApartmentFilter{Space: &IntRange{Max: intPtr(65)}}, Matched, ""},
		{"area below min", ApartmentFilter{Space: &IntRange{Min: intPtr(66)}}, Matched, ""},
		{"any chosen locality", ApartmentFilter{Location: []string{"Wedding", "Friedenau"}}, Matched, ""},
		{"other locality", ApartmentFilter{Location: []string{"Mitte"}}, NotMatched, "locality"},
		{"legacy equal bounds", ApartmentFilter{Rooms: &RoomFilter{Min: intPtr(2), Max: intPtr(2)}}, InsufficientData, "invalid_filter"},
		{"invalid locality", ApartmentFilter{Location: []string{"Tempelhof-Schöneberg"}}, InsufficientData, "invalid_filter"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := MatchListing(matchingListing(), tc.filter); got != (MatchResult{tc.status, tc.reason}) {
				t.Fatalf("match = %+v", got)
			}
		})
	}
}

func TestMatchHalfOpenBounds(t *testing.T) {
	for _, tc := range []struct {
		value float64
		want  MatchStatus
	}{{1.5, NotMatched}, {2, Matched}, {2.5, Matched}, {3, NotMatched}, {3.5, NotMatched}} {
		listing := matchingListing()
		listing.Rooms = tc.value
		filter := ApartmentFilter{Rooms: &RoomFilter{Min: intPtr(2), Max: intPtr(3)}}
		if got := MatchListing(listing, filter); got.Status != tc.want {
			t.Fatalf("rooms %v: %+v", tc.value, got)
		}
	}
}

func TestMatchUnknownDataAndMismatchPriority(t *testing.T) {
	listing := matchingListing()
	listing.Area, listing.Localities = nil, nil
	for _, tc := range []struct {
		filter ApartmentFilter
		want   MatchResult
	}{
		{ApartmentFilter{}, MatchResult{Matched, ""}},
		{ApartmentFilter{Space: &IntRange{Min: intPtr(1)}}, MatchResult{Matched, ""}},
		{ApartmentFilter{Location: []string{"Mitte"}}, MatchResult{InsufficientData, "unknown_locality"}},
		{ApartmentFilter{Space: &IntRange{Min: intPtr(1)}, Price: &IntRange{Max: intPtr(100)}}, MatchResult{NotMatched, "price"}},
	} {
		if got := MatchListing(listing, tc.filter); got != tc.want {
			t.Fatalf("unknown data: %+v, want %+v", got, tc.want)
		}
	}
	listing.Localities = []string{"Neukölln"}
	filter := ApartmentFilter{Space: &IntRange{Min: intPtr(1)}, Location: []string{"Mitte"}}
	if got := MatchListing(listing, filter); got != (MatchResult{NotMatched, "locality"}) {
		t.Fatal("unknown area hid a known locality mismatch", got)
	}
	listing = matchingListing()
	listing.Paywall, listing.ExchangeRequired = true, true
	if got := MatchListing(listing, ApartmentFilter{}); got.Status != Matched {
		t.Fatal("unconfigured restrictions were added", got)
	}
	listing.Rooms = math.NaN()
	if got := MatchListing(listing, ApartmentFilter{}); got != (MatchResult{InsufficientData, "invalid_listing"}) {
		t.Fatal("invalid listing was matched", got)
	}
}

func TestMatchingIgnoresStoredAreaRestrictions(t *testing.T) {
	for _, bounds := range []*IntRange{
		{Min: intPtr(65), Max: intPtr(80)},
		{Min: intPtr(100)},
		{Max: intPtr(10)},
		{Min: intPtr(65), Max: intPtr(65)},
		{Min: intPtr(80), Max: intPtr(65)},
		{Min: intPtr(-1)},
		{},
	} {
		filter := ApartmentFilter{Space: bounds}
		for _, area := range []*float64{nil, floatPtr(45.5), floatPtr(65), floatPtr(90)} {
			listing := matchingListing()
			listing.Area = area
			if got := MatchListing(listing, filter); got != (MatchResult{Matched, ""}) {
				t.Fatal("stored area restriction affected matching", got, bounds, area)
			}
		}
		filter.Price = &IntRange{Max: intPtr(1000)}
		if got := MatchListing(matchingListing(), filter); got != (MatchResult{NotMatched, "price"}) {
			t.Fatal("disabled area changed another condition", got)
		}
	}
}

func floatPtr(value float64) *float64 {
	return &value
}

func TestMatchLocalitiesOnly(t *testing.T) {
	for _, tc := range []struct {
		selected []string
		locality string
		want     MatchResult
	}{
		{[]string{"Prenzlauer Berg"}, "Prenzlauer Berg", MatchResult{Matched, ""}},
		{[]string{"Prenzlauer Berg"}, "Weißensee", MatchResult{NotMatched, "locality"}},
		{[]string{"Pankow"}, "Prenzlauer Berg", MatchResult{NotMatched, "locality"}},
		{[]string{"Pankow"}, "Pankow", MatchResult{Matched, ""}},
		{[]string{"Wedding", "Prenzlauer Berg"}, "Wedding", MatchResult{Matched, ""}},
		{[]string{"Prenzlauer Berg"}, "", MatchResult{InsufficientData, "unknown_locality"}},
		{nil, "", MatchResult{Matched, ""}},
		{[]string{"Friedrichshain-Kreuzberg"}, "Prenzlauer Berg", MatchResult{InsufficientData, "invalid_filter"}},
	} {
		listing := matchingListing()
		listing.Localities = nil
		if tc.locality != "" {
			listing.Localities = []string{tc.locality}
		}

		if got := MatchListing(listing, ApartmentFilter{Location: tc.selected}); got != tc.want {
			t.Errorf("selected %v, locality %q: got %+v, want %+v", tc.selected, tc.locality, got, tc.want)
		}
	}
}

func TestMatchSeveralLocalities(t *testing.T) {
	for _, tc := range []struct {
		selected   []string
		localities []string
		want       MatchResult
	}{
		{[]string{"Wedding"}, []string{"Mitte", "Wedding"}, MatchResult{Matched, ""}},
		{[]string{"Mitte"}, []string{"Mitte", "Wedding"}, MatchResult{Matched, ""}},
		{[]string{"Pankow"}, []string{"Mitte", "Wedding"}, MatchResult{NotMatched, "locality"}},
		{[]string{"Wedding", "Pankow"}, []string{"Mitte", "Wedding"}, MatchResult{Matched, ""}},
		{[]string{"Pankow", "Moabit"}, []string{"Mitte", "Wedding"}, MatchResult{NotMatched, "locality"}},
		{[]string{"Pankow"}, []string{}, MatchResult{InsufficientData, "unknown_locality"}},
		{nil, []string{"Mitte", "Wedding"}, MatchResult{Matched, ""}},
		{nil, []string{}, MatchResult{Matched, ""}},
	} {
		listing := matchingListing()
		listing.Localities = tc.localities
		if got := MatchListing(listing, ApartmentFilter{Location: tc.selected}); got != tc.want {
			t.Errorf("selected %v, localities %v: got %+v, want %+v", tc.selected, tc.localities, got, tc.want)
		}
	}
}
