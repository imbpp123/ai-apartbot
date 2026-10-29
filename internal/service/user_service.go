package service

import (
	"context"
	"fmt"
	"io"

	"github.com/google/uuid"

	"apartbot/internal/domain"
)

type UserService struct {
	repository UserStore
	random     io.Reader
}

func NewUserService(repository UserStore, random io.Reader) *UserService {
	return &UserService{repository: repository, random: random}
}

func (s *UserService) Create(ctx context.Context) (domain.User, error) {
	id, err := uuid.NewRandomFromReader(s.random)
	if err != nil {
		return domain.User{}, fmt.Errorf("generate user ID: %w", err)
	}

	user := domain.User{ID: id}
	if err := s.repository.Create(ctx, user); err != nil {
		return domain.User{}, fmt.Errorf("save user: %w", err)
	}

	return user, nil
}

func (s *UserService) Get(ctx context.Context, id uuid.UUID) (domain.User, error) {
	if err := (domain.User{ID: id}).Validate(); err != nil {
		return domain.User{}, err
	}

	user, err := s.repository.Get(ctx, id)
	if err != nil {
		return domain.User{}, fmt.Errorf("load user: %w", err)
	}

	return user, nil
}
