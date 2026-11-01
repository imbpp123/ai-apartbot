package domain

import "github.com/google/uuid"

type SourceCursor struct {
	ID        uuid.UUID
	AccountID int64
	Source    string
	MessageID int
}
