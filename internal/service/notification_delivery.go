package service

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"strconv"
	"sync"
	"time"

	"github.com/google/uuid"

	"apartbot/internal/domain"
)

const notificationLease = 30 * time.Second

// watchInterval is the pause between two searches for stale notifications.
const watchInterval = 10 * time.Second

const lossAlertInterval = time.Hour

type NotificationDeliveryStore interface {
	Claim(context.Context, uuid.UUID, time.Time, time.Time) (domain.NotificationDelivery, error)
	Prepare(context.Context, domain.NotificationDelivery, time.Time, time.Time, func(domain.DeliveryState) (domain.Notification, error)) (domain.NotificationDelivery, error)
	Finish(context.Context, domain.NotificationDelivery, domain.DeliveryResult) error
	// CloseStale ends notifications that can no longer be sent and returns how
	// many expired and how many used all attempts.
	CloseStale(context.Context, time.Time) (expired, failed int, err error)
}

type NotificationSender interface {
	SendNotification(context.Context, string, func(context.Context) (NotificationMessage, error)) (int, error)
}

type DeliveryError struct {
	Code       string
	RetryAfter time.Duration
}

func (e *DeliveryError) Error() string {
	return e.Code
}

type NotificationDelivery struct {
	translations *Translations
	store        NotificationDeliveryStore
	sender       NotificationSender
	random       io.Reader
	now          func() time.Time
	pause        func(context.Context, time.Duration) error
	claimMu      sync.Mutex
	mu           sync.Mutex
	lastAlert    time.Time
}

func NewNotificationDelivery(store NotificationDeliveryStore, sender NotificationSender, random io.Reader, translations ...*Translations) *NotificationDelivery {
	p := &NotificationDelivery{store: store, sender: sender, random: random, now: time.Now, pause: pauseDelivery}
	if len(translations) > 0 {
		p.translations = translations[0]
	}
	return p
}

// Run sends notifications one by one. Several Run calls can work in parallel.
func (p *NotificationDelivery) Run(ctx context.Context) error {
	for ctx.Err() == nil {
		worked, err := p.ProcessOne(ctx)
		var failure *DeliveryError
		if errors.As(err, &failure) && failure.Code == "unauthorized" {
			return fmt.Errorf("telegram notification delivery stopped; check TELEGRAM_BOT_TOKEN")
		}
		if err != nil && ctx.Err() == nil {
			slog.Warn("notification delivery failed; will retry", "component", "notification_delivery")
		}
		if !worked || err != nil {
			if err := p.pause(ctx, time.Second); err != nil {
				return err
			}
		}
	}
	return ctx.Err()
}

// Watch closes notifications that nobody can send in time and reports them.
func (p *NotificationDelivery) Watch(ctx context.Context) error {
	for ctx.Err() == nil {
		expired, failed, err := p.store.CloseStale(ctx, p.now())
		if err != nil && ctx.Err() == nil {
			slog.Warn("notification delivery failed; will retry", "component", "notification_delivery")
		}

		p.reportLoss("expired", expired)
		p.reportLoss("attempts_exhausted", failed)

		if err := p.pause(ctx, watchInterval); err != nil {
			return err
		}
	}

	return ctx.Err()
}

// reportLoss logs notifications that users will not get. The first loss and
// then one loss per hour are errors, the others are warnings.
func (p *NotificationDelivery) reportLoss(reason string, count int) {
	if count == 0 {
		return
	}

	p.mu.Lock()
	now := p.now()
	alert := p.lastAlert.IsZero() || now.Sub(p.lastAlert) >= lossAlertInterval
	if alert {
		p.lastAlert = now
	}
	p.mu.Unlock()

	level := slog.LevelWarn
	if alert {
		level = slog.LevelError
	}

	slog.Log(context.Background(), level, "notifications were not delivered", "component", "notification_delivery", "reason", reason, "count", count)
}

func (p *NotificationDelivery) ProcessOne(ctx context.Context) (bool, error) {
	if err := ctx.Err(); err != nil {
		return false, err
	}
	token, err := uuid.NewRandomFromReader(p.random)
	if err != nil {
		return false, fmt.Errorf("generate delivery claim: %w", err)
	}
	now := p.now()
	// Claims run one after another. Two parallel claims do not see each other
	// and could take two notifications of the same user.
	p.claimMu.Lock()
	delivery, err := p.store.Claim(ctx, token, now, now.Add(notificationLease))
	p.claimMu.Unlock()
	if errors.Is(err, domain.ErrNoNotification) {
		return false, nil
	}
	if err != nil {
		return false, err
	}

	attempted := false
	var prepareErr error
	deadline := delivery.ExpiresAt
	if delivery.LeaseUntil.Before(deadline) {
		deadline = delivery.LeaseUntil
	}
	sendCtx, cancel := context.WithDeadline(ctx, deadline)
	messageID, sendErr := p.sender.SendNotification(sendCtx, delivery.TelegramID, func(ctx context.Context) (NotificationMessage, error) {
		now := p.now()
		var links []NotificationLink
		fresh, err := p.store.Prepare(ctx, delivery, now, now.Add(notificationLease), func(state domain.DeliveryState) (domain.Notification, error) {
			notification, err := prepareDelivery(state, p.now(), p.translations)
			if err == nil && state.ParseStatus == "parsed" {
				language := notification.FilterSnapshot.NotificationLanguage
				if notification.Kind == "acceptance" {
					language = "ru"
				}
				links = notificationLinks(state.Listing, language, p.translations.Lookup(language))
			}
			return notification, err
		})
		if err != nil {
			prepareErr = err
			return NotificationMessage{}, err
		}
		delivery, attempted = fresh, true
		message := NotificationMessage{Text: fresh.Text, Links: links}
		if offset, length, ok := cardBold(fresh.Text); ok {
			message.Bold = &TextSpan{Offset: offset, Length: length}
		}
		return message, nil
	})
	cancel()

	result, terminal := deliveryOutcome(delivery, p.now(), messageID, sendErr)
	if !terminal && !attempted {
		if prepareErr != nil {
			return true, prepareErr
		}
		return true, sendErr
	}
	var failure *DeliveryError
	if errors.As(sendErr, &failure) && failure.Code == "unauthorized" {
		finishCtx, stop := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer stop()
		_ = p.store.Finish(finishCtx, delivery, result)
		return true, failure
	}
	// A user who blocked the bot is normal, so it is not a loss.
	if result.Status == "expired" || result.Status == "failed" && result.ErrorCode != "forbidden" {
		p.reportLoss(result.ErrorCode, 1)
	}

	return true, p.finish(ctx, delivery, result)
}

func prepareDelivery(state domain.DeliveryState, now time.Time, translations ...*Translations) (domain.Notification, error) {
	n := state.Delivery.Notification
	deadline := domain.NotificationDeadline(state.SourceAccountID, state.SentAt)
	if deadline.Before(n.ExpiresAt) {
		n.ExpiresAt = deadline
	}
	if now.After(n.ExpiresAt) {
		return domain.Notification{}, domain.ErrNotificationExpired
	}
	if n.Kind == "acceptance" {
		if state.Recipient.Blocked || state.TelegramID != n.TelegramID || strconv.FormatInt(state.SourceAccountID, 10) != state.TelegramID {
			return domain.Notification{}, domain.ErrNotificationCancelled
		}
		state.Delivery.Notification = n
		return prepareAcceptanceReport(state)
	}
	if state.ParseStatus != "parsed" || state.Filter == nil || state.Recipient.Blocked || state.TelegramID != n.TelegramID ||
		state.Listing.URL != n.URL || domain.MatchListing(state.Listing, *state.Filter).Status != domain.Matched {
		return domain.Notification{}, domain.ErrNotificationCancelled
	}
	var catalogs []TextCatalog
	if len(translations) > 0 {
		catalogs = append(catalogs, translations[0].Lookup(state.Filter.NotificationLanguage))
	}
	text, err := compactNotification(state.Listing, state.Filter.NotificationLanguage, catalogs...)
	if err != nil {
		return domain.Notification{}, err
	}
	n.Text, n.FilterSnapshot = text, state.Filter.Clone()
	return n, nil
}

func deliveryOutcome(delivery domain.NotificationDelivery, now time.Time, messageID int, err error) (domain.DeliveryResult, bool) {
	if err == nil && messageID > 0 {
		return domain.DeliveryResult{Status: "sent", SentAt: now, MessageID: messageID}, true
	}
	if errors.Is(err, domain.ErrNotificationCancelled) {
		return domain.DeliveryResult{Status: "cancelled", ErrorCode: "no_longer_matches"}, true
	}
	var failure *DeliveryError
	if errors.As(err, &failure) {
		switch failure.Code {
		case "unauthorized", "forbidden", "invalid_request", "invalid_recipient", "message_too_long":
			return domain.DeliveryResult{Status: "failed", ErrorCode: failure.Code}, true
		}
	}
	if errors.Is(err, domain.ErrNotificationExpired) || !now.Before(delivery.ExpiresAt) {
		return domain.DeliveryResult{Status: "expired", ErrorCode: "expired"}, true
	}
	delay := retryDelay(delivery.Attempts)
	code := "temporary"
	if failure != nil && failure.Code == "rate_limited" {
		delay, code = max(time.Second, failure.RetryAfter), "rate_limited"
	}
	if delivery.Attempts >= domain.MaxDeliveryAttempts {
		return domain.DeliveryResult{Status: "failed", ErrorCode: code}, true
	}
	next := now.Add(delay)
	if !next.Before(delivery.ExpiresAt) {
		return domain.DeliveryResult{Status: "expired", ErrorCode: "retry_after_expiry"}, true
	}
	return domain.DeliveryResult{Status: "pending", ErrorCode: code, NextAttemptAt: next}, false
}

// retryDelay returns the wait after the given number of attempts. All waits
// together cover about five minutes.
func retryDelay(attempts int) time.Duration {
	switch {
	case attempts <= 1:
		return 2 * time.Second
	case attempts == 2:
		return 10 * time.Second
	case attempts == 3:
		return 30 * time.Second
	default:
		return time.Minute
	}
}

func (p *NotificationDelivery) finish(ctx context.Context, delivery domain.NotificationDelivery, result domain.DeliveryResult) error {
	for ctx.Err() == nil {
		err := p.store.Finish(ctx, delivery, result)
		if err == nil || errors.Is(err, domain.ErrDeliveryLost) {
			return nil
		}
		slog.Warn("notification result save failed; will retry", "notification_id", delivery.ID)
		if err := p.pause(ctx, time.Second); err != nil {
			break
		}
	}
	finishCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	err := p.store.Finish(finishCtx, delivery, result)
	if errors.Is(err, domain.ErrDeliveryLost) {
		return nil
	}
	return err
}

func pauseDelivery(ctx context.Context, delay time.Duration) error {
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}
