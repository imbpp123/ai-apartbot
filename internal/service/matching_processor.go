package service

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"time"

	"github.com/google/uuid"

	"apartbot/internal/domain"
)

type MatchingStore interface {
	// MatchBatch prepares filter pages under one transaction and marks all candidates processed.
	// An error must roll back both notifications and progress.
	MatchBatch(context.Context, int64, string, time.Time, func([]domain.MatchingListing, []domain.Subscription) ([]domain.Notification, error)) (bool, error)
}

type MatchingProcessor struct {
	translations *Translations
	store        MatchingStore
	random       io.Reader
	now          func() time.Time
}

func NewMatchingProcessor(store MatchingStore, random io.Reader, translations ...*Translations) *MatchingProcessor {
	p := &MatchingProcessor{store: store, random: random, now: time.Now}
	if len(translations) > 0 {
		p.translations = translations[0]
	}
	return p
}

func (p *MatchingProcessor) Process(ctx context.Context, accountID int64, source string) error {
	for ctx.Err() == nil {
		more, err := p.store.MatchBatch(ctx, accountID, source, p.now().Add(-domain.SourceMessageMaxAge),
			func(listings []domain.MatchingListing, subscriptions []domain.Subscription) ([]domain.Notification, error) {
				return p.prepare(accountID, listings, subscriptions)
			})
		if err != nil {
			return err
		}
		if !more {
			return nil
		}
	}
	return ctx.Err()
}

func (p *MatchingProcessor) prepare(accountID int64, listings []domain.MatchingListing, subscriptions []domain.Subscription) ([]domain.Notification, error) {
	var notifications []domain.Notification
	for _, subscription := range subscriptions {
		if err := subscription.Filter.Validate(); err != nil {
			slog.Warn("active filter is invalid; matching skipped", "filter_id", subscription.Filter.ID, "user_id", subscription.UserID)
			continue
		}
		for _, candidate := range listings {
			now := p.now()
			if candidate.SentAt.Before(now.Add(-domain.SourceMessageMaxAge)) {
				continue
			}
			if domain.MatchListing(candidate.Listing, subscription.Filter).Status != domain.Matched {
				continue
			}
			id, err := uuid.NewRandomFromReader(p.random)
			if err != nil {
				return nil, fmt.Errorf("generate notification ID: %w", err)
			}
			notifications = append(notifications, domain.Notification{
				ID: id, UserID: subscription.UserID, ListingID: candidate.Listing.ID,
				TelegramID: subscription.TelegramID, URL: candidate.Listing.URL,
				FilterSnapshot: subscription.Filter.Clone(), Text: formatNotification(candidate.Listing, subscription.Filter.NotificationLanguage, p.translations.Lookup(subscription.Filter.NotificationLanguage)),
				CreatedAt: now, ExpiresAt: domain.NotificationDeadline(accountID, candidate.SentAt), Status: "pending",
			})
		}
	}
	return notifications, nil
}
