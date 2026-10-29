package service

import (
	"bytes"
	"context"
	"errors"
	"io"
	"testing"

	"github.com/google/uuid"

	"apartbot/internal/domain"
)

func TestUserServiceCreatesUsers(t *testing.T) {
	store := &userStoreStub{}
	data := make([]byte, 32)
	for i := range data {
		data[i] = byte(i)
	}

	users := NewUserService(store, bytes.NewReader(data))
	for _, want := range []uuid.UUID{
		uuid.MustParse("00010203-0405-4607-8809-0a0b0c0d0e0f"),
		uuid.MustParse("10111213-1415-4617-9819-1a1b1c1d1e1f"),
	} {
		user, err := users.Create(t.Context())
		if err != nil || user.ID != want {
			t.Fatalf("want ID %s, got %+v, error %v", want, user, err)
		}

		if err := user.Validate(); err != nil {
			t.Fatal(err)
		}

		if saved, err := store.Get(t.Context(), user.ID); err != nil || saved != user {
			t.Fatal("created user was not saved")
		}
	}
}

type failingUserStore struct {
	userStoreStub
	err   error
	calls int
}

func (s *failingUserStore) Create(context.Context, domain.User) error {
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
			user, err := NewUserService(store, bytes.NewReader(tc.data)).Create(t.Context())
			if !errors.Is(err, tc.want) || user != (domain.User{}) || store.calls != 0 {
				t.Fatalf("random failure changed storage: user %+v, error %v, calls %d", user, err, store.calls)
			}
		})
	}
}

func TestUserServiceStorageFailure(t *testing.T) {
	want := errors.New("storage failed")
	store := &failingUserStore{err: want}
	user, err := NewUserService(store, bytes.NewReader(make([]byte, 16))).Create(t.Context())
	if !errors.Is(err, want) || user != (domain.User{}) || store.calls != 1 {
		t.Fatalf("storage failure was lost: user %+v, error %v", user, err)
	}
}

func TestUserServiceDuplicateID(t *testing.T) {
	store := &userStoreStub{}
	users := NewUserService(store, bytes.NewReader(make([]byte, 32)))
	first, err := users.Create(t.Context())
	if err != nil {
		t.Fatal(err)
	}

	second, err := users.Create(t.Context())
	if err == nil || second != (domain.User{}) {
		t.Fatal("duplicate ID accepted")
	}

	if saved, err := store.Get(t.Context(), first.ID); err != nil || saved != first {
		t.Fatal("duplicate creation changed the saved user")
	}
}

type lookupUserStore struct {
	userStoreStub
	err  error
	gets int
	ctx  context.Context
}

func (s *lookupUserStore) Get(ctx context.Context, id uuid.UUID) (domain.User, error) {
	s.gets++
	s.ctx = ctx
	if s.err != nil {
		return domain.User{}, s.err
	}

	return s.userStoreStub.Get(ctx, id)
}

func TestUserServiceGet(t *testing.T) {
	user := domain.User{ID: testUserID, TelegramID: "1234567890"}
	store := &lookupUserStore{userStoreStub: userStoreStub{users: map[uuid.UUID]domain.User{user.ID: user}}}
	service := NewUserService(store, bytes.NewReader(nil))
	got, err := service.Get(t.Context(), user.ID)
	if err != nil || got != user || store.gets != 1 || store.ctx != t.Context() || len(store.users) != 1 {
		t.Fatal("existing user was not loaded", got, err)
	}
}

func TestUserServiceGetFailures(t *testing.T) {
	for _, id := range []uuid.UUID{uuid.Nil, uuid.MustParse("00000000-0000-1000-8000-000000000001"), uuid.MustParse("00000000-0000-4000-c000-000000000001")} {
		store := &lookupUserStore{}
		if user, err := NewUserService(store, bytes.NewReader(nil)).Get(t.Context(), id); err == nil || user != (domain.User{}) || store.gets != 0 {
			t.Fatal("invalid ID reached the store", user, err)
		}
	}

	store := &lookupUserStore{}
	service := NewUserService(store, bytes.NewReader(nil))
	if user, err := service.Get(t.Context(), testUserID); !errors.Is(err, domain.ErrUserNotFound) || user != (domain.User{}) || len(store.users) != 0 {
		t.Fatal("missing user was created or accepted", user, err)
	}

	for _, want := range []error{errors.New("read failed"), context.Canceled} {
		store.err = want
		if user, err := service.Get(t.Context(), testUserID); !errors.Is(err, want) || user != (domain.User{}) || len(store.users) != 0 {
			t.Fatal("lookup error was lost", user, err)
		}
	}
}
