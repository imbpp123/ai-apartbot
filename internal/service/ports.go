package service

import (
	"context"

	"github.com/google/uuid"

	"apartbot/internal/domain"
)

type UserStore interface {
	Create(context.Context, domain.User) error
	Get(context.Context, uuid.UUID) (domain.User, error)
}

type FilterStore interface {
	ReadEditable(context.Context, uuid.UUID) (domain.ApartmentFilter, error)
	SaveEditable(context.Context, uuid.UUID, domain.ApartmentFilter) error
	ReadActive(context.Context, uuid.UUID) (domain.ApartmentFilter, error)
	SaveActive(context.Context, uuid.UUID, domain.ApartmentFilter) error
}

type ConversationStore interface {
	Append(context.Context, uuid.UUID, domain.Message) error
	Read(context.Context, uuid.UUID) ([]domain.Message, error)
}

type Model interface {
	Respond(context.Context, []domain.Message, []ModelExchange) (ModelReply, error)
}

type UI interface {
	Read(context.Context, string) (string, error)
	Write(string) error
}

// Output sends a complete reply before returning success.
type Output interface {
	Write(context.Context, string) error
}

type TelegramUserStore interface {
	GetByTelegramID(context.Context, string) (domain.User, error)
	RegisterTelegram(context.Context, domain.User) (domain.User, error)
}
