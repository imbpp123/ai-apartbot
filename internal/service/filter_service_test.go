package service

import (
	"testing"

	"apartbot/internal/domain"
	"apartbot/internal/repository"
)

func TestFilterServiceRejectsInvalidUpdate(t *testing.T) {
	r := &repository.InMemoryFilterRepository{}
	s := NewFilterService(r)
	changes := domain.FilterChanges{Rooms: domain.Change[*domain.IntRange]{Present: true, Value: &domain.IntRange{}}}
	if _, err := s.Update(changes); err == nil {
		t.Fatal("invalid update accepted")
	}

	if !r.ReadEditable().Equal(domain.ApartmentFilter{}) {
		t.Fatal("invalid update changed the stored filter")
	}
}

func TestFilterServiceRejectsInvalidPreparation(t *testing.T) {
	r := &repository.InMemoryFilterRepository{}
	if err := r.SaveEditable(domain.ApartmentFilter{Rooms: &domain.IntRange{}}); err != nil {
		t.Fatal(err)
	}

	s := NewFilterService(r)
	if _, err := s.Prepare("en"); err == nil {
		t.Fatal("invalid filter prepared")
	}
}

func TestFilterServiceRejectsInvalidActivation(t *testing.T) {
	r := &repository.InMemoryFilterRepository{}
	active := domain.ApartmentFilter{Location: []string{"Mitte"}}
	if err := r.SaveActive(active); err != nil {
		t.Fatal(err)
	}

	s := NewFilterService(r)
	if _, err := s.Prepare("en"); err != nil {
		t.Fatal(err)
	}

	if err := r.SaveEditable(domain.ApartmentFilter{Rooms: &domain.IntRange{}}); err != nil {
		t.Fatal(err)
	}

	if _, err := s.Activate(); err == nil {
		t.Fatal("invalid filter activated")
	}

	if got := r.ReadActive(); got == nil || !got.Equal(active) {
		t.Fatal("invalid activation changed the active filter")
	}
}
