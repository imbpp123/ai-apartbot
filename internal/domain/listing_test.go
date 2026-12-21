package domain

import (
	"math"
	"testing"
)

func TestListingValidation(t *testing.T) {
	for _, tc := range []struct {
		name   string
		change func(*Listing)
		valid  bool
	}{
		{"valid", func(*Listing) {}, true},
		{"zero price", func(l *Listing) { l.PriceEUR = 0 }, true},
		{"known locality", func(l *Listing) { l.Localities = []string{"Friedenau"} }, true},
		{"several localities", func(l *Listing) { l.Localities = []string{"Mitte", "Wedding"} }, true},
		{"empty localities", func(l *Listing) { l.Localities = []string{} }, true},
		{"whole district", func(l *Listing) { l.Localities = []string{"Tempelhof-Schöneberg"} }, false},
		{"one unknown locality", func(l *Listing) { l.Localities = []string{"Mitte", "Nowhere"} }, false},
		{"empty locality", func(l *Listing) { l.Localities = []string{""} }, false},
		{"duplicate locality", func(l *Listing) { l.Localities = []string{"Mitte", "Wedding", "Mitte"} }, false},
		{"period", func(l *Listing) { l.RentalPeriod = "other" }, false},
		{"rooms", func(l *Listing) { l.Rooms = 0 }, false},
		{"NaN rooms", func(l *Listing) { l.Rooms = math.NaN() }, false},
		{"infinite rooms", func(l *Listing) { l.Rooms = math.Inf(1) }, false},
		{"price", func(l *Listing) { l.PriceEUR = -1 }, false},
		{"address", func(l *Listing) { l.Address = " " }, false},
		{"URL", func(l *Listing) { l.URL = "" }, false},
		{"external ID", func(l *Listing) { l.ExternalID = "" }, false},
		{"zero area", func(l *Listing) {
			value := 0.0
			l.Area = &value
		}, false},
		{"NaN area", func(l *Listing) {
			value := math.NaN()
			l.Area = &value
		}, false},
		{"infinite area", func(l *Listing) {
			value := math.Inf(1)
			l.Area = &value
		}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			listing := Listing{RentalPeriod: "long", Rooms: 3.5, PriceEUR: 1200, Address: "Berlin", URL: "https://example.com", ExternalID: "123"}
			tc.change(&listing)
			if (listing.Validate() == nil) != tc.valid {
				t.Fatal("wrong validation result", listing)
			}
		})
	}
}
