package repository

import (
	"slices"
	"testing"

	"apartbot/internal/domain"
)

func intPtr(n int) *int { return &n }

func stringPtr(s string) *string { return &s }

func TestInMemoryFilterRepositoryCopies(t *testing.T) {
	r := &InMemoryFilterRepository{}
	if r.ReadActive() != nil {
		t.Fatal("active should be absent")
	}

	f := domain.ApartmentFilter{RentalPeriod: stringPtr("long"), Rooms: &domain.IntRange{Min: intPtr(1)}, Location: []string{"Mitte"}}
	if err := r.SaveEditable(f); err != nil {
		t.Fatal(err)
	}

	if err := r.SaveActive(f); err != nil {
		t.Fatal(err)
	}

	*f.RentalPeriod = "short"
	*f.Rooms.Min = 3
	f.Location[0] = "Pankow"
	got := r.ReadEditable()
	if *got.Rooms.Min != 1 || *got.RentalPeriod != "long" || got.Location[0] != "Mitte" {
		t.Fatal("save did not copy")
	}

	*got.Rooms.Min = 8
	got.Location[0] = "Pankow"
	active := r.ReadActive()
	*active.Rooms.Min = 9
	if *r.ReadEditable().Rooms.Min != 1 || *r.ReadActive().Rooms.Min != 1 {
		t.Fatal("read did not copy")
	}
}

func TestInMemoryFilterRepositoryDoesNotValidate(t *testing.T) {
	for _, tc := range []struct {
		name   string
		filter domain.ApartmentFilter
	}{
		{"invalid rental period", domain.ApartmentFilter{RentalPeriod: stringPtr("invalid")}},
		{"empty range", domain.ApartmentFilter{Rooms: &domain.IntRange{}}},
		{"negative bound", domain.ApartmentFilter{Price: &domain.IntRange{Max: intPtr(-1)}}},
		{"empty location", domain.ApartmentFilter{Location: []string{}}},
		{"unknown district", domain.ApartmentFilter{Location: []string{"unknown"}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := &InMemoryFilterRepository{}
			if err := r.SaveEditable(tc.filter); err != nil {
				t.Fatal(err)
			}

			if !r.ReadEditable().Equal(tc.filter) {
				t.Fatal("editable filter was not stored")
			}

			if err := r.SaveActive(tc.filter); err != nil {
				t.Fatal(err)
			}

			if active := r.ReadActive(); active == nil || !active.Equal(tc.filter) {
				t.Fatal("active filter was not stored")
			}
		})
	}
}

func TestInMemoryConversationRepository(t *testing.T) {
	r := &InMemoryConversationRepository{}
	if len(r.Read()) != 0 {
		t.Fatal("history should be empty")
	}

	messages := []domain.Message{
		{Role: domain.RoleUser, Content: "  original  "},
		{Role: domain.RoleAgent, Content: "answer"},
		{},
		{Role: domain.RoleUser, Content: ""},
		{Role: domain.RoleAgent, Content: " \n"},
		{Role: "system", Content: "text"},
	}

	for _, m := range messages {
		if err := r.Append(m); err != nil {
			t.Fatal(err)
		}
	}

	if !slices.Equal(r.Read(), messages) {
		t.Fatal("messages were not stored in order")
	}

	copy := r.Read()
	copy[0].Content = "changed"
	if !slices.Equal(r.Read(), messages) {
		t.Fatal("history changed")
	}
}
