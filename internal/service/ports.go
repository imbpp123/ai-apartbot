package service

import (
	"context"

	"github.com/google/uuid"

	"apartbot/internal/domain"
)

type UserStore interface {
	Create(domain.User) error
	Get(uuid.UUID) (domain.User, bool)
}

type FilterStore interface {
	ReadEditable(uuid.UUID) domain.ApartmentFilter
	SaveEditable(uuid.UUID, domain.ApartmentFilter) error
	ReadActive(uuid.UUID) *domain.ApartmentFilter
	SaveActive(uuid.UUID, domain.ApartmentFilter) error
}

type ConversationStore interface {
	Append(uuid.UUID, domain.Message) error
	Read(uuid.UUID) []domain.Message
}

type Model interface {
	Respond(context.Context, []domain.Message, []ModelExchange) (ModelReply, error)
}

type UI interface {
	Read(context.Context, string) (string, error)
	Write(string) error
}
