package repository

import (
	"github.com/google/uuid"

	"apartbot/internal/domain"
)

type InMemoryConversationRepository struct {
	messages map[uuid.UUID][]domain.Message
}

func (r *InMemoryConversationRepository) Append(id uuid.UUID, m domain.Message) error {
	if r.messages == nil {
		r.messages = make(map[uuid.UUID][]domain.Message)
	}

	r.messages[id] = append(r.messages[id], m)
	return nil
}

func (r *InMemoryConversationRepository) Read(id uuid.UUID) []domain.Message {
	return append([]domain.Message(nil), r.messages[id]...)
}
