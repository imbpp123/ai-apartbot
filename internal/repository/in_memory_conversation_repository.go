package repository

import "apartbot/internal/domain"

type InMemoryConversationRepository struct{ messages []domain.Message }

func (r *InMemoryConversationRepository) Append(m domain.Message) error {
	r.messages = append(r.messages, m)
	return nil
}

func (r *InMemoryConversationRepository) Read() []domain.Message {
	return append([]domain.Message(nil), r.messages...)
}
