package service

import (
	"context"

	"apartbot/internal/domain"
)

type FilterStore interface {
	ReadEditable() domain.ApartmentFilter
	SaveEditable(domain.ApartmentFilter) error
	ReadActive() *domain.ApartmentFilter
	SaveActive(domain.ApartmentFilter) error
}

type ConversationStore interface {
	Append(domain.Message) error
	Read() []domain.Message
}

type Model interface {
	Respond(context.Context, []domain.Message, []ModelExchange) (ModelReply, error)
}

type UI interface {
	Read(context.Context, string) (string, error)
	Write(string) error
}
