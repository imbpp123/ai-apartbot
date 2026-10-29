package repository

import (
	"slices"
	"testing"

	"github.com/google/uuid"

	"apartbot/internal/domain"
)

var testUserID = uuid.MustParse("00000000-0000-4000-8000-000000000001")

func intPtr(n int) *int { return &n }

func stringPtr(s string) *string { return &s }

func TestInMemoryFilterRepositoryCopies(t *testing.T) {
	r := &InMemoryFilterRepository{}
	if r.ReadActive(testUserID) != nil {
		t.Fatal("active should be absent")
	}

	f := domain.ApartmentFilter{RentalPeriod: stringPtr("long"), Rooms: &domain.IntRange{Min: intPtr(1)}, Location: []string{"Mitte"}}
	if err := r.SaveEditable(testUserID, f); err != nil {
		t.Fatal(err)
	}

	if err := r.SaveActive(testUserID, f); err != nil {
		t.Fatal(err)
	}

	*f.RentalPeriod = "short"
	*f.Rooms.Min = 3
	f.Location[0] = "Pankow"
	got := r.ReadEditable(testUserID)
	if *got.Rooms.Min != 1 || *got.RentalPeriod != "long" || got.Location[0] != "Mitte" {
		t.Fatal("save did not copy")
	}

	*got.Rooms.Min = 8
	got.Location[0] = "Pankow"
	active := r.ReadActive(testUserID)
	*active.Rooms.Min = 9
	if *r.ReadEditable(testUserID).Rooms.Min != 1 || *r.ReadActive(testUserID).Rooms.Min != 1 {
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
			if err := r.SaveEditable(testUserID, tc.filter); err != nil {
				t.Fatal(err)
			}

			if !r.ReadEditable(testUserID).Equal(tc.filter) {
				t.Fatal("editable filter was not stored")
			}

			if err := r.SaveActive(testUserID, tc.filter); err != nil {
				t.Fatal(err)
			}

			if active := r.ReadActive(testUserID); active == nil || !active.Equal(tc.filter) {
				t.Fatal("active filter was not stored")
			}
		})
	}
}

func TestInMemoryConversationRepository(t *testing.T) {
	r := &InMemoryConversationRepository{}
	if len(r.Read(testUserID)) != 0 {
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
		if err := r.Append(testUserID, m); err != nil {
			t.Fatal(err)
		}
	}

	if !slices.Equal(r.Read(testUserID), messages) {
		t.Fatal("messages were not stored in order")
	}

	copy := r.Read(testUserID)
	copy[0].Content = "changed"
	if !slices.Equal(r.Read(testUserID), messages) {
		t.Fatal("history changed")
	}
}

func TestInMemoryFilterRepositoryUserIsolation(t *testing.T) {
	r := &InMemoryFilterRepository{}
	otherID := uuid.MustParse("00000000-0000-4000-8000-000000000002")
	first := domain.ApartmentFilter{Location: []string{"Mitte"}}
	second := domain.ApartmentFilter{Location: []string{"Pankow"}}
	if err := r.SaveEditable(testUserID, first); err != nil {
		t.Fatal(err)
	}

	if err := r.SaveActive(testUserID, first); err != nil {
		t.Fatal(err)
	}

	if !r.ReadEditable(otherID).Equal(domain.ApartmentFilter{}) || r.ReadActive(otherID) != nil {
		t.Fatal("new user inherited another user's filters")
	}

	if err := r.SaveEditable(otherID, second); err != nil {
		t.Fatal(err)
	}

	if err := r.SaveActive(otherID, second); err != nil {
		t.Fatal(err)
	}

	if err := r.SaveEditable(testUserID, domain.ApartmentFilter{}); err != nil {
		t.Fatal(err)
	}

	if !r.ReadEditable(testUserID).Equal(domain.ApartmentFilter{}) || !r.ReadActive(testUserID).Equal(first) {
		t.Fatal("editing changed the active filter")
	}

	if !r.ReadEditable(otherID).Equal(second) || !r.ReadActive(otherID).Equal(second) {
		t.Fatal("editing changed another user's filters")
	}
}

func TestInMemoryConversationRepositoryUserIsolation(t *testing.T) {
	r := &InMemoryConversationRepository{}
	otherID := uuid.MustParse("00000000-0000-4000-8000-000000000002")
	first := domain.Message{Role: domain.RoleUser, Content: "first"}
	second := domain.Message{Role: domain.RoleAgent, Content: "second"}
	for _, item := range []struct {
		id      uuid.UUID
		message domain.Message
	}{{testUserID, first}, {otherID, second}, {testUserID, second}} {
		if err := r.Append(item.id, item.message); err != nil {
			t.Fatal(err)
		}
	}

	if !slices.Equal(r.Read(testUserID), []domain.Message{first, second}) || !slices.Equal(r.Read(otherID), []domain.Message{second}) {
		t.Fatal("user histories were mixed")
	}

	r.Read(otherID)[0].Content = "changed"
	if r.Read(testUserID)[1] != second || r.Read(otherID)[0] != second {
		t.Fatal("read changed the stored histories")
	}

	if len(r.Read(uuid.MustParse("00000000-0000-4000-8000-000000000003"))) != 0 {
		t.Fatal("new user inherited a history")
	}
}
