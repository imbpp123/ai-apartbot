package service

import (
	"bytes"
	"context"
	"errors"
	"io"
	"testing"

	"apartbot/internal/domain"
)

type telegramStoreStub struct {
	user  domain.User
	key   string
	ctx   context.Context
	err   error
	calls int
}

func (s *telegramStoreStub) RegisterTelegram(ctx context.Context, user domain.User) (domain.User, error) {
	s.calls++
	s.ctx = ctx
	if s.err != nil {
		return domain.User{}, s.err
	}
	if s.user.ID == testUserID {
		return s.user, nil
	}

	s.user = user
	return user, nil
}

func (s *telegramStoreStub) GetByTelegramID(ctx context.Context, key string) (domain.User, error) {
	s.calls++
	s.ctx = ctx
	s.key = key
	return s.user, s.err
}

func TestTelegramUserRegistration(t *testing.T) {
	store := &telegramStoreStub{}
	users := NewTelegramUserService(store, bytes.NewReader(make([]byte, 32)))
	user, err := users.Register(t.Context(), 12345678901)
	if err != nil || user.TelegramID != "12345678901" || user.Validate() != nil || store.ctx != t.Context() {
		t.Fatal(user, err, store)
	}

	store.user.ID = testUserID
	got, err := users.Register(t.Context(), 12345678901)
	if err != nil || got.ID != testUserID {
		t.Fatal("existing registration was replaced", got, err)
	}

	got, err = users.Get(t.Context(), 12345678901)
	if err != nil || got != store.user || store.key != "12345678901" {
		t.Fatal("Telegram identity was not passed to storage", got, err)
	}
}

func TestTelegramUserRegistrationFailures(t *testing.T) {
	for _, telegramID := range []int64{0, -1} {
		store := &telegramStoreStub{}
		users := NewTelegramUserService(store, bytes.NewReader(nil))
		if _, err := users.Register(t.Context(), telegramID); err == nil || store.calls != 0 {
			t.Fatal("invalid Telegram ID reached storage")
		}
	}

	store := &telegramStoreStub{}
	users := NewTelegramUserService(store, bytes.NewReader(nil))
	if _, err := users.Register(t.Context(), 1); !errors.Is(err, io.EOF) || store.calls != 0 {
		t.Fatal("random failure was ignored", err)
	}
	if _, err := users.Get(t.Context(), 0); err == nil || store.calls != 0 {
		t.Fatal("invalid lookup reached storage")
	}

	for _, failure := range []error{domain.ErrUserNotFound, context.Canceled, errors.New("storage failed")} {
		store.err = failure
		users = NewTelegramUserService(store, bytes.NewReader(make([]byte, 16)))
		if _, err := users.Register(t.Context(), 1); !errors.Is(err, failure) {
			t.Fatal("registration error lost", err)
		}
		if _, err := users.Get(t.Context(), 1); !errors.Is(err, failure) {
			t.Fatal("lookup error lost", err)
		}
	}
}

func (*telegramStoreStub) UnblockTelegram(context.Context, string) error {
	return nil
}
