package service

import (
	"context"
	"fmt"

	"github.com/google/uuid"

	"apartbot/internal/domain"
)

type userStoreStub struct {
	users map[uuid.UUID]domain.User
}

func (r *userStoreStub) Create(_ context.Context, user domain.User) error {
	if _, exists := r.users[user.ID]; exists {
		return fmt.Errorf("user already exists")
	}

	if r.users == nil {
		r.users = make(map[uuid.UUID]domain.User)
	}

	r.users[user.ID] = user
	return nil
}

func (r *userStoreStub) Get(_ context.Context, id uuid.UUID) (domain.User, error) {
	user, exists := r.users[id]
	if !exists {
		return domain.User{}, domain.ErrUserNotFound
	}

	return user, nil
}

type filterStoreStub struct {
	editable map[uuid.UUID]domain.ApartmentFilter
	active   map[uuid.UUID]domain.ApartmentFilter
}

func (r *filterStoreStub) ReadEditable(_ context.Context, id uuid.UUID) (domain.ApartmentFilter, error) {
	f, exists := r.editable[id]
	if !exists {
		return domain.ApartmentFilter{}, domain.ErrFilterNotFound
	}

	return f.Clone(), nil
}

func (r *filterStoreStub) SaveEditable(_ context.Context, id uuid.UUID, f domain.ApartmentFilter) error {
	if r.editable == nil {
		r.editable = make(map[uuid.UUID]domain.ApartmentFilter)
	}

	r.editable[id] = f.Clone()
	return nil
}

func (r *filterStoreStub) ReadActive(_ context.Context, id uuid.UUID) (domain.ApartmentFilter, error) {
	active, exists := r.active[id]
	if !exists {
		return domain.ApartmentFilter{}, domain.ErrFilterNotFound
	}

	return active.Clone(), nil
}

func (r *filterStoreStub) SaveActive(_ context.Context, id uuid.UUID, f domain.ApartmentFilter) error {
	if r.active == nil {
		r.active = make(map[uuid.UUID]domain.ApartmentFilter)
	}

	r.active[id] = f.Clone()
	return nil
}

type conversationStoreStub struct {
	messages map[uuid.UUID][]domain.Message
}

func (r *conversationStoreStub) Append(_ context.Context, id uuid.UUID, m domain.Message) error {
	if r.messages == nil {
		r.messages = make(map[uuid.UUID][]domain.Message)
	}

	r.messages[id] = append(r.messages[id], m)
	return nil
}

func (r *conversationStoreStub) Read(_ context.Context, id uuid.UUID) ([]domain.Message, error) {
	return append([]domain.Message(nil), r.messages[id]...), nil
}
