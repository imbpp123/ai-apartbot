package repository

import (
	"testing"

	"github.com/google/uuid"

	"apartbot/internal/domain"
)

func TestInMemoryUserRepository(t *testing.T) {
	r := &InMemoryUserRepository{}
	if user, exists := r.Get(testUserID); exists || user != (domain.User{}) {
		t.Fatal("missing user was found")
	}

	for _, id := range []uuid.UUID{testUserID, uuid.MustParse("00000000-0000-4000-8000-000000000002")} {
		user := domain.User{ID: id}
		if err := r.Create(user); err != nil {
			t.Fatal(err)
		}

		user.ID[15]++
		got, exists := r.Get(id)
		if !exists || got.ID != id {
			t.Fatal("user was not saved independently")
		}

		if err := r.Create(got); err == nil {
			t.Fatal("duplicate user accepted")
		}

		got.ID[15]++
		if saved, exists := r.Get(id); !exists || saved.ID != id {
			t.Fatal("read changed the saved user")
		}
	}

	if _, exists := r.Get(uuid.MustParse("00000000-0000-4000-8000-000000000003")); exists {
		t.Fatal("unknown user returned another user")
	}
}
