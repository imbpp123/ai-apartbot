package service

import (
	"testing"

	"github.com/google/uuid"

	"apartbot/internal/domain"
	"apartbot/internal/repository"
)

var testUserID = uuid.MustParse("00000000-0000-4000-8000-000000000001")

func newFilterService(t *testing.T, store FilterStore, id uuid.UUID) *FilterService {
	t.Helper()
	filters, err := NewFilterService(store, id)
	if err != nil {
		t.Fatal(err)
	}

	return filters
}

func TestFilterServiceRejectsInvalidUserID(t *testing.T) {
	for _, id := range []uuid.UUID{uuid.Nil, uuid.MustParse("00000000-0000-1000-8000-000000000001"), uuid.MustParse("00000000-0000-4000-c000-000000000001")} {
		filters, err := NewFilterService(&repository.InMemoryFilterRepository{}, id)
		if err == nil || filters != nil {
			t.Fatal("invalid user ID accepted")
		}
	}
}

func TestFilterServiceRejectsInvalidUpdate(t *testing.T) {
	r := &repository.InMemoryFilterRepository{}
	s := newFilterService(t, r, testUserID)
	changes := domain.FilterChanges{Rooms: domain.Change[*domain.IntRange]{Present: true, Value: &domain.IntRange{}}}
	if _, err := s.Update(changes); err == nil {
		t.Fatal("invalid update accepted")
	}

	if !r.ReadEditable(testUserID).Equal(domain.ApartmentFilter{}) {
		t.Fatal("invalid update changed the stored filter")
	}
}

func TestFilterServiceRejectsInvalidPreparation(t *testing.T) {
	r := &repository.InMemoryFilterRepository{}
	if err := r.SaveEditable(testUserID, domain.ApartmentFilter{Rooms: &domain.IntRange{}}); err != nil {
		t.Fatal(err)
	}

	s := newFilterService(t, r, testUserID)
	if _, err := s.Prepare("en"); err == nil {
		t.Fatal("invalid filter prepared")
	}
}

func TestFilterServiceRejectsInvalidActivation(t *testing.T) {
	r := &repository.InMemoryFilterRepository{}
	active := domain.ApartmentFilter{Location: []string{"Mitte"}}
	if err := r.SaveActive(testUserID, active); err != nil {
		t.Fatal(err)
	}

	s := newFilterService(t, r, testUserID)
	if _, err := s.Prepare("en"); err != nil {
		t.Fatal(err)
	}

	if err := r.SaveEditable(testUserID, domain.ApartmentFilter{Rooms: &domain.IntRange{}}); err != nil {
		t.Fatal(err)
	}

	if _, err := s.Activate(); err == nil {
		t.Fatal("invalid filter activated")
	}

	if got := r.ReadActive(testUserID); got == nil || !got.Equal(active) {
		t.Fatal("invalid activation changed the active filter")
	}
}
