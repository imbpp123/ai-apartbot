package domain

import (
	"time"

	"github.com/google/uuid"
)

const SourceMessageMaxAge = 5 * time.Minute

// WebNotificationMaxAge is longer than SourceMessageMaxAge because the first
// check of a web source sends all its flats at once, and Telegram accepts only
// about one message per second for each user.
const WebNotificationMaxAge = time.Hour

// NotificationDeadline returns the time after which a notification about a
// source message is not sent any more.
func NotificationDeadline(accountID int64, sentAt time.Time) time.Time {
	if accountID == WebOfferAccountID {
		return sentAt.Add(WebNotificationMaxAge)
	}

	return sentAt.Add(SourceMessageMaxAge)
}

type SourceMessage struct {
	ID        uuid.UUID
	AccountID int64
	Source    string
	MessageID int
	SentAt    time.Time
	Text      string
	Payload   []byte
	// ExternalKey is the offer key of a web source, empty for Telegram.
	ExternalKey string
}

func (m SourceMessage) IsFresh(now time.Time) bool {
	return !m.SentAt.Before(now.Add(-SourceMessageMaxAge))
}
