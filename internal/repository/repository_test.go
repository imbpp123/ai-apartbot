package repository

import (
	"context"
	"testing"

	"github.com/google/uuid"

	"apartbot/internal/domain"
)

var testUserID = uuid.MustParse("00000000-0000-4000-8000-000000000001")

type filterReader interface {
	ReadEditable(context.Context, uuid.UUID) (domain.ApartmentFilter, error)
	ReadActive(context.Context, uuid.UUID) (*domain.ApartmentFilter, error)
}

type historyReader interface {
	Read(context.Context, uuid.UUID) ([]domain.Message, error)
}

func readEditable(t *testing.T, store filterReader, id uuid.UUID) domain.ApartmentFilter {
	t.Helper()
	f, err := store.ReadEditable(t.Context(), id)
	if err != nil {
		t.Fatal(err)
	}

	return f
}

func readActive(t *testing.T, store filterReader, id uuid.UUID) *domain.ApartmentFilter {
	t.Helper()
	f, err := store.ReadActive(t.Context(), id)
	if err != nil {
		t.Fatal(err)
	}

	return f
}

func readHistory(t *testing.T, store historyReader, id uuid.UUID) []domain.Message {
	t.Helper()
	history, err := store.Read(t.Context(), id)
	if err != nil {
		t.Fatal(err)
	}

	return history
}

func intPtr(n int) *int { return &n }

func stringPtr(s string) *string { return &s }
