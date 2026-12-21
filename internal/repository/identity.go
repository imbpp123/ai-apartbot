package repository

import "github.com/google/uuid"

func nullableID(id uuid.UUID) any {
	if id == uuid.Nil {
		return nil
	}
	return id.String()
}

// newID keeps an ID from the caller and generates a missing one.
func newID(id uuid.UUID) string {
	if id == uuid.Nil {
		return uuid.NewString()
	}

	return id.String()
}
