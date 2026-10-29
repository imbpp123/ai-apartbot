package service

import (
	"bytes"
	"errors"
	"io"
	"testing"

	"github.com/google/uuid"

	"apartbot/internal/domain"
	"apartbot/internal/repository"
)

func TestUserServiceCreatesUsers(t *testing.T) {
	store := &repository.InMemoryUserRepository{}
	data := make([]byte, 32)
	for i := range data {
		data[i] = byte(i)
	}

	users := NewUserService(store, bytes.NewReader(data))
	for _, want := range []uuid.UUID{
		uuid.MustParse("00010203-0405-4607-8809-0a0b0c0d0e0f"),
		uuid.MustParse("10111213-1415-4617-9819-1a1b1c1d1e1f"),
	} {
		user, err := users.Create()
		if err != nil || user.ID != want {
			t.Fatalf("want ID %s, got %+v, error %v", want, user, err)
		}

		if err := user.Validate(); err != nil {
			t.Fatal(err)
		}

		if saved, exists := store.Get(user.ID); !exists || saved != user {
			t.Fatal("created user was not saved")
		}
	}
}

type failingUserStore struct {
	repository.InMemoryUserRepository
	err   error
	calls int
}

func (s *failingUserStore) Create(domain.User) error {
	s.calls++
	return s.err
}

func TestUserServiceRandomFailures(t *testing.T) {
	for _, tc := range []struct {
		name string
		data []byte
		want error
	}{
		{"empty", nil, io.EOF},
		{"partial", make([]byte, 15), io.ErrUnexpectedEOF},
	} {
		t.Run(tc.name, func(t *testing.T) {
			store := &failingUserStore{}
			user, err := NewUserService(store, bytes.NewReader(tc.data)).Create()
			if !errors.Is(err, tc.want) || user != (domain.User{}) || store.calls != 0 {
				t.Fatalf("random failure changed storage: user %+v, error %v, calls %d", user, err, store.calls)
			}
		})
	}
}

func TestUserServiceStorageFailure(t *testing.T) {
	want := errors.New("storage failed")
	store := &failingUserStore{err: want}
	user, err := NewUserService(store, bytes.NewReader(make([]byte, 16))).Create()
	if !errors.Is(err, want) || user != (domain.User{}) || store.calls != 1 {
		t.Fatalf("storage failure was lost: user %+v, error %v", user, err)
	}
}

func TestUserServiceDuplicateID(t *testing.T) {
	store := &repository.InMemoryUserRepository{}
	users := NewUserService(store, bytes.NewReader(make([]byte, 32)))
	first, err := users.Create()
	if err != nil {
		t.Fatal(err)
	}

	second, err := users.Create()
	if err == nil || second != (domain.User{}) {
		t.Fatal("duplicate ID accepted")
	}

	if saved, exists := store.Get(first.ID); !exists || saved != first {
		t.Fatal("duplicate creation changed the saved user")
	}
}
