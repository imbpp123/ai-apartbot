package service

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/google/uuid"

	"apartbot/internal/domain"
)

var testUserID = uuid.MustParse("00000000-0000-4000-8000-000000000001")

func readEditable(t *testing.T, store FilterStore, id uuid.UUID) domain.ApartmentFilter {
	t.Helper()
	f, err := store.ReadEditable(t.Context(), id)
	if err != nil && !errors.Is(err, domain.ErrFilterNotFound) {
		t.Fatal(err)
	}

	return f
}

func readActive(t *testing.T, store FilterStore, id uuid.UUID) *domain.ApartmentFilter {
	t.Helper()
	f, err := store.ReadActive(t.Context(), id)
	if errors.Is(err, domain.ErrFilterNotFound) {
		return nil
	}
	if err != nil {
		t.Fatal(err)
	}

	return &f
}

func readHistory(t *testing.T, store ConversationStore, id uuid.UUID) []domain.Message {
	t.Helper()
	history, err := store.Read(t.Context(), id)
	if err != nil {
		t.Fatal(err)
	}

	return history
}

func confirmationPending(t *testing.T, tools *ToolOrchestration) bool {
	t.Helper()
	pending, err := tools.ConfirmationPending(t.Context())
	if err != nil {
		t.Fatal(err)
	}

	return pending
}

type readFailingStore struct {
	filterStoreStub
	editableError error
	activeError   error
	reads         int
	failOnRead    int
	writes        int
}

func (s *readFailingStore) ReadEditable(ctx context.Context, id uuid.UUID) (domain.ApartmentFilter, error) {
	s.reads++
	if s.editableError != nil && (s.failOnRead == 0 || s.reads == s.failOnRead) {
		return domain.ApartmentFilter{}, s.editableError
	}

	return s.filterStoreStub.ReadEditable(ctx, id)
}

func (s *readFailingStore) ReadActive(ctx context.Context, id uuid.UUID) (domain.ApartmentFilter, error) {
	if s.activeError != nil {
		return domain.ApartmentFilter{}, s.activeError
	}

	return s.filterStoreStub.ReadActive(ctx, id)
}

func (s *readFailingStore) SaveEditable(ctx context.Context, id uuid.UUID, f domain.ApartmentFilter) error {
	s.writes++
	return s.filterStoreStub.SaveEditable(ctx, id, f)
}

func (s *readFailingStore) SaveActive(ctx context.Context, id uuid.UUID, f domain.ApartmentFilter) error {
	s.writes++
	return s.filterStoreStub.SaveActive(ctx, id, f)
}

func TestFilterServiceReadFailures(t *testing.T) {
	want := errors.New("database read failed")
	store := &readFailingStore{editableError: want, activeError: want}
	s := newFilterService(t, store, testUserID)
	if _, err := s.ReadEditable(t.Context()); !errors.Is(err, want) {
		t.Fatal("editable error was lost", err)
	}

	if _, err := s.ReadActive(t.Context()); !errors.Is(err, want) {
		t.Fatal("active error was lost", err)
	}

	if _, err := s.Update(t.Context(), domain.FilterChanges{}); !errors.Is(err, want) {
		t.Fatal("update ignored read failure", err)
	}

	if _, err := s.Prepare(t.Context(), "en"); !errors.Is(err, want) || s.prepared != nil {
		t.Fatal("prepare ignored read failure", err)
	}

	store.editableError = nil
	if _, err := s.Prepare(t.Context(), "en"); err != nil {
		t.Fatal(err)
	}

	store.editableError = want
	if _, err := s.Activate(t.Context()); !errors.Is(err, want) || s.prepared != nil || store.writes != 0 {
		t.Fatal("activation ignored read failure or retained a snapshot", err)
	}
}

func TestFilterServiceMissingFilters(t *testing.T) {
	for _, missing := range []error{domain.ErrFilterNotFound, fmt.Errorf("read filter: %w", domain.ErrFilterNotFound)} {
		store := &readFailingStore{editableError: missing, activeError: missing}
		s := newFilterService(t, store, testUserID)
		if f, err := s.ReadEditable(t.Context()); err != nil || !f.Equal(domain.ApartmentFilter{}) {
			t.Fatal("missing editable filter was not treated as empty", f, err)
		}

		if f, err := s.ReadActive(t.Context()); err != nil || f != nil {
			t.Fatal("missing active filter was not treated as inactive", f, err)
		}

		changes := domain.FilterChanges{Price: domain.Change[*domain.IntRange]{Present: true, Value: &domain.IntRange{Max: intPtr(900)}}}
		if f, err := s.Update(t.Context(), changes); err != nil || f.Price == nil || f.Price.Max == nil || *f.Price.Max != 900 || store.writes != 1 {
			t.Fatal("first filter update failed", f, err)
		}

		store.activeError = nil
		if err := store.SaveActive(t.Context(), testUserID, domain.ApartmentFilter{}); err != nil {
			t.Fatal(err)
		}

		if f, err := s.ReadActive(t.Context()); err != nil || f == nil || !f.Equal(domain.ApartmentFilter{}) {
			t.Fatal("empty active filter was treated as missing", f, err)
		}
	}
}

func TestFilterServicePreservesOtherReadErrors(t *testing.T) {
	for _, want := range []error{domain.ErrUserNotFound, context.Canceled} {
		store := &readFailingStore{editableError: want, activeError: want}
		s := newFilterService(t, store, testUserID)
		if _, err := s.ReadEditable(t.Context()); !errors.Is(err, want) {
			t.Fatal("editable read error was hidden", err)
		}

		if f, err := s.ReadActive(t.Context()); f != nil || !errors.Is(err, want) {
			t.Fatal("active read error was hidden", err)
		}
	}
}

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
		filters, err := NewFilterService(&filterStoreStub{}, id)
		if err == nil || filters != nil {
			t.Fatal("invalid user ID accepted")
		}
	}
}

func TestFilterServiceRejectsInvalidUpdate(t *testing.T) {
	r := &filterStoreStub{}
	s := newFilterService(t, r, testUserID)
	changes := domain.FilterChanges{Rooms: domain.Change[*domain.RoomFilter]{Present: true, Value: &domain.RoomFilter{}}}
	if _, err := s.Update(t.Context(), changes); err == nil {
		t.Fatal("invalid update accepted")
	}

	if !readEditable(t, r, testUserID).Equal(domain.ApartmentFilter{}) {
		t.Fatal("invalid update changed the stored filter")
	}
}

func TestFilterServiceRejectsInvalidPreparation(t *testing.T) {
	r := &filterStoreStub{}
	if err := r.SaveEditable(t.Context(), testUserID, domain.ApartmentFilter{Rooms: &domain.RoomFilter{}}); err != nil {
		t.Fatal(err)
	}

	s := newFilterService(t, r, testUserID)
	if _, err := s.Prepare(t.Context(), "en"); err == nil {
		t.Fatal("invalid filter prepared")
	}
}

func TestFilterServiceRejectsInvalidActivation(t *testing.T) {
	r := &filterStoreStub{}
	active := domain.ApartmentFilter{Location: []string{"Mitte"}}
	if err := r.SaveActive(t.Context(), testUserID, active); err != nil {
		t.Fatal(err)
	}

	s := newFilterService(t, r, testUserID)
	if _, err := s.Prepare(t.Context(), "en"); err != nil {
		t.Fatal(err)
	}

	if err := r.SaveEditable(t.Context(), testUserID, domain.ApartmentFilter{Rooms: &domain.RoomFilter{}}); err != nil {
		t.Fatal(err)
	}

	if _, err := s.Activate(t.Context()); err == nil {
		t.Fatal("invalid filter activated")
	}

	if got := readActive(t, r, testUserID); got == nil || !got.Equal(active) {
		t.Fatal("invalid activation changed the active filter")
	}
}
