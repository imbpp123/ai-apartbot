package domain

import (
	"errors"
	"time"

	"github.com/google/uuid"
)

var ErrNoNotification = errors.New("no ready notification")

var ErrDeliveryLost = errors.New("notification claim is no longer active")

var ErrNotificationExpired = errors.New("notification expired")

var ErrNotificationCancelled = errors.New("notification no longer matches")

// MaxDeliveryAttempts limits how often one notification is sent. A lost answer
// from Telegram can hide a success, so the number stays small.
const MaxDeliveryAttempts = 8

type NotificationDelivery struct {
	Notification
	ClaimToken     uuid.UUID
	LeaseUntil     time.Time
	Attempts       int
	RecipientEpoch int64
}

type DeliveryState struct {
	Delivery            NotificationDelivery
	Listing             Listing
	SentAt              time.Time
	ParseStatus         string
	ParseReasonCode     string
	SourceAccountID     int64
	SourceMessageNumber int
	TelegramID          string
	Recipient           TelegramRecipient
	Filter              *ApartmentFilter
}

type TelegramRecipient struct {
	Blocked bool
	Epoch   int64
}

type DeliveryResult struct {
	Status        string
	ErrorCode     string
	NextAttemptAt time.Time
	SentAt        time.Time
	MessageID     int
}
