package domain

import (
	"time"

	"github.com/google/uuid"
)

const SourceMessageMaxAge = 5 * time.Minute

type SourceMessage struct {
	ID        uuid.UUID
	AccountID int64
	Source    string
	MessageID int
	SentAt    time.Time
	Text      string
	Payload   []byte
}

func (m SourceMessage) IsFresh(now time.Time) bool {
	return !m.SentAt.Before(now.Add(-SourceMessageMaxAge))
}
