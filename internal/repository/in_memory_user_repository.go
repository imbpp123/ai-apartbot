package repository

import (
	"fmt"

	"github.com/google/uuid"

	"apartbot/internal/domain"
)

type InMemoryUserRepository struct {
	users map[uuid.UUID]domain.User
}

func (r *InMemoryUserRepository) Create(user domain.User) error {
	if _, exists := r.users[user.ID]; exists {
		return fmt.Errorf("user already exists")
	}

	if r.users == nil {
		r.users = make(map[uuid.UUID]domain.User)
	}

	r.users[user.ID] = user
	return nil
}

func (r *InMemoryUserRepository) Get(id uuid.UUID) (domain.User, bool) {
	user, exists := r.users[id]
	return user, exists
}
