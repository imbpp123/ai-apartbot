package repository

import "apartbot/internal/domain"

type ConversationRepository struct{ messages []domain.Message }

func (r *ConversationRepository) Append(m domain.Message) error {
	if err := m.Validate(); err != nil {
		return err
	}
	r.messages = append(r.messages, m)
	return nil
}

func (r *ConversationRepository) Read() []domain.Message {
	return append([]domain.Message(nil), r.messages...)
}
