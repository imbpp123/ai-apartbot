package service

import (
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

func (s *UserService) Create() (domain.User, error) {
	id, err := uuid.NewRandomFromReader(s.random)
	if err != nil {
		return domain.User{}, fmt.Errorf("generate user ID: %w", err)
	}

	user := domain.User{ID: id}
	if err := s.repository.Create(user); err != nil {
		return domain.User{}, fmt.Errorf("save user: %w", err)
	}

	return user, nil
}
