package domain

import (
	"github.com/google/uuid"
	"time"
)

type SourceMessage struct {
	ID        uuid.UUID
	AccountID int64
	Source    string
	MessageID int
	SentAt    time.Time
	Text      string
	Payload   []byte
}
