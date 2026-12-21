package service

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/google/uuid"

	"apartbot/internal/domain"
)

// UsageStore counts model turns per user and calendar day.
type UsageStore interface {
	Reserve(context.Context, uuid.UUID, time.Time, domain.UsageLimits) (domain.UsageDecision, error)
	ReleaseNotice(context.Context, uuid.UUID, time.Time) error
}

// DailyLimiter decides if a user message may start a model turn. Days are
// calendar days in Europe/Berlin.
type DailyLimiter struct {
	store    UsageStore
	limits   domain.UsageLimits
	now      func() time.Time
	location *time.Location
}

func NewDailyLimiter(store UsageStore, limits domain.UsageLimits, now func() time.Time) (*DailyLimiter, error) {
	if store == nil || now == nil {
		return nil, fmt.Errorf("usage store and clock are required")
	}

	if limits.User < 1 || limits.Global < 1 {
		return nil, fmt.Errorf("daily message limits must be positive")
	}

	location, err := time.LoadLocation("Europe/Berlin")
	if err != nil {
		return nil, fmt.Errorf("load Berlin time zone: %w", err)
	}

	return &DailyLimiter{store: store, limits: limits, now: now, location: location}, nil
}

// Check counts the message if it is allowed. It logs the first refusal of a
// user per day and the first global refusal per day.
func (l *DailyLimiter) Check(ctx context.Context, userID uuid.UUID) (domain.UsageDecision, error) {
	day := l.now().In(l.location)
	decision, err := l.store.Reserve(ctx, userID, day, l.limits)
	if err != nil {
		return domain.UsageDecision{}, err
	}

	if decision.Outcome == domain.UsageUserLimit && decision.Notify {
		slog.Warn("daily message limit reached", "user_id", userID.String())
	}

	if decision.Alert {
		slog.Error("global daily message limit reached")
	}

	return decision, nil
}

// ReleaseNotice marks today's limit notice of the user as not sent, so the
// next refused message gets the notice again. Use it when sending fails.
func (l *DailyLimiter) ReleaseNotice(ctx context.Context, userID uuid.UUID) error {
	return l.store.ReleaseNotice(ctx, userID, l.now().In(l.location))
}
