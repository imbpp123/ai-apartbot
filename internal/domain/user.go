package domain

import (
	"fmt"

	"github.com/google/uuid"
)

type User struct {
	ID         uuid.UUID
	TelegramID string
}

func (u User) Validate() error {
	if u.ID.Version() != 4 || u.ID.Variant() != uuid.RFC4122 {
		return fmt.Errorf("user ID must be a UUID v4")
	}

	return nil
}
