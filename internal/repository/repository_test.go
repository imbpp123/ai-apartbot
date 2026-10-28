package repository

import (
	"testing"

	"apartbot/internal/domain"
)

func intPtr(n int) *int { return &n }

func stringPtr(s string) *string { return &s }

func TestFilterRepositoryCopiesAndValidation(t *testing.T) {
	r := &FilterRepository{}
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

	if err := r.SaveEditable(domain.ApartmentFilter{Rooms: &domain.IntRange{}}); err == nil {
		t.Fatal("invalid save")
	}

	if err := r.SaveActive(domain.ApartmentFilter{Rooms: &domain.IntRange{}}); err == nil || *r.ReadActive().Rooms.Min != 1 {
		t.Fatal("invalid save changed active")
	}
}

func TestConversationRepository(t *testing.T) {
	r := &ConversationRepository{}
	for _, m := range []domain.Message{{Role: domain.RoleUser, Content: ""}, {Role: domain.RoleAgent, Content: " \n"}, {Role: "system", Content: "text"}} {
		if r.Append(m) == nil {
			t.Fatal("invalid message accepted")
		}
	}

	for _, m := range []domain.Message{{Role: domain.RoleUser, Content: "  original  "}, {Role: domain.RoleAgent, Content: "answer"}} {
		if err := r.Append(m); err != nil {
			t.Fatal(err)
		}
	}

	copy := r.Read()
	copy[0].Content = "changed"
	if r.Read()[0].Content != "  original  " || r.Read()[1].Role != domain.RoleAgent {
		t.Fatal("history changed")
	}
}
