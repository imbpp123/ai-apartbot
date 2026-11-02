package telegrambot

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-telegram/bot"
	"github.com/google/uuid"

	"apartbot/internal/domain"
	"apartbot/internal/service"
)

type recipientStub struct {
	state   domain.TelegramRecipient
	err     error
	blocked []int64
}

func TestTelegramRetryDelayDoesNotOverflow(t *testing.T) {
	for _, tc := range []struct {
		seconds int
		want    time.Duration
	}{
		{-1, time.Second}, {0, time.Second}, {7, 7 * time.Second}, {int(^uint(0) >> 1), time.Duration(1<<63 - 1)},
	} {
		if got := telegramRetryDelay(tc.seconds); got != tc.want {
			t.Fatalf("delay for %d = %v, want %v", tc.seconds, got, tc.want)
		}
	}
}

func TestNotificationDoesNotSplitDialogueReply(t *testing.T) {
	r, client, _, _ := newRuntime(t, 1, 1)
	entered, release := make(chan struct{}), make(chan struct{})
	var once sync.Once
	client.onSend = func() {
		once.Do(func() {
			close(entered)
			<-release
		})
	}
	dialogueDone, notificationDone := make(chan error, 1), make(chan error, 1)
	go func() { dialogueDone <- r.sender.send(t.Context(), 42, strings.Repeat("a", 4097)) }()
	<-entered
	go func() {
		_, err := r.SendNotification(t.Context(), "42", func(context.Context) (string, error) { return "Notification", nil })
		notificationDone <- err
	}()
	close(release)
	if err := <-dialogueDone; err != nil {
		t.Fatal(err)
	}
	if err := <-notificationDone; err != nil {
		t.Fatal(err)
	}
	if len(client.messages) != 3 || len(client.messages[0].text) != 4096 || client.messages[1].text != "a" || client.messages[2].text != "Notification" {
		t.Fatal("notification interleaved dialogue chunks", client.messages)
	}
}

func (s *recipientStub) TelegramRecipient(context.Context, string) (domain.TelegramRecipient, error) {
	return s.state, s.err
}

func (s *recipientStub) BlockTelegram(_ context.Context, _ string, epoch int64) error {
	s.blocked = append(s.blocked, epoch)
	return s.err
}

func TestNotificationSenderOneAttemptAndSafeErrors(t *testing.T) {
	for _, tc := range []struct {
		err  error
		code string
	}{
		{nil, ""},
		{bot.ErrorForbidden, "forbidden"},
		{bot.ErrorUnauthorized, "unauthorized"},
		{bot.ErrorBadRequest, "invalid_request"},
		{bot.ErrorNotFound, "invalid_request"},
		{bot.ErrorConflict, "invalid_request"},
		{&bot.MigrateError{MigrateToChatID: 42}, "invalid_recipient"},
		{&bot.TooManyRequestsError{RetryAfter: 60}, "rate_limited"},
		{errors.New("https://api.telegram.org/bot-secret-token network failed"), "temporary"},
	} {
		t.Run(tc.code, func(t *testing.T) {
			r, client, _, _ := newRuntime(t, 1, 1)
			if tc.err != nil {
				client.errors = []error{tc.err}
			}
			called := false
			messageID, err := r.SendNotification(t.Context(), "42", func(context.Context) (string, error) {
				called = true
				return "Prepared", nil
			})
			if !called || len(client.messages) != 1 || client.messages[0].text != "Prepared" {
				t.Fatal("notification was retried or changed", err)
			}
			if tc.err == nil {
				if err != nil || messageID != 123 {
					t.Fatal("Telegram message ID lost", messageID, err)
				}
			} else {
				var failure *service.DeliveryError
				if !errors.As(err, &failure) || failure.Code != tc.code || strings.Contains(err.Error(), "secret") {
					t.Fatal("error classification or redaction failed", err)
				}
				if tc.code == "rate_limited" && (failure.RetryAfter != time.Minute || r.sender.cooldown.IsZero()) {
					t.Fatal("shared cooldown was not applied", failure)
				}
			}
		})
	}
}

func TestNotificationSenderSkipsInvalidWork(t *testing.T) {
	for _, mode := range []string{"invalid recipient", "blocked", "missing user", "database error", "prepare error", "cancelled", "chat locked"} {
		t.Run(mode, func(t *testing.T) {
			r, client, _, _ := newRuntime(t, 1, 1)
			recipients := &recipientStub{}
			r.sender.recipients = recipients
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			id := "42"
			failure := errors.New("preparation failed")
			prepare := func(context.Context) (string, error) { return "Prepared", nil }
			switch mode {
			case "invalid recipient":
				id = "not-an-ID"
			case "blocked":
				recipients.state.Blocked = true
			case "missing user":
				recipients.err = domain.ErrUserNotFound
			case "database error":
				recipients.err = failure
			case "prepare error":
				prepare = func(context.Context) (string, error) { return "", failure }
			case "cancelled":
				prepare = func(context.Context) (string, error) {
					cancel()
					return "Prepared", nil
				}
			case "chat locked":
				unlock, err := r.sender.lockChat(ctx, 42)
				if err != nil {
					t.Fatal(err)
				}
				defer unlock()
				cancel()
			}
			_, err := r.SendNotification(ctx, id, prepare)
			if err == nil || len(client.messages) != 0 {
				t.Fatal("invalid work reached Telegram", err)
			}
		})
	}
}

func TestDialogueForbiddenIsPersisted(t *testing.T) {
	r, client, _, _ := newRuntime(t, 1, 1)
	recipients := &recipientStub{state: domain.TelegramRecipient{Epoch: 7}}
	r.sender.recipients = recipients
	client.errors = []error{bot.ErrorForbidden}
	if err := r.sender.send(t.Context(), 42, "Reply"); !errors.Is(err, bot.ErrorForbidden) || len(recipients.blocked) != 1 || recipients.blocked[0] != 7 {
		t.Fatal("blocked recipient was not persisted", err, recipients.blocked)
	}
}

type runtimeDeliveryStore struct {
	recipientStub
	claim domain.NotificationDelivery
}

func (s *runtimeDeliveryStore) Claim(_ context.Context, token uuid.UUID, _ time.Time, until time.Time) (domain.NotificationDelivery, error) {
	s.claim.ClaimToken, s.claim.LeaseUntil = token, until
	return s.claim, nil
}

func (s *runtimeDeliveryStore) Prepare(_ context.Context, claim domain.NotificationDelivery, _ time.Time, _ time.Time,
	prepare func(domain.DeliveryState) (domain.Notification, error)) (domain.NotificationDelivery, error) {
	n, err := prepare(domain.DeliveryState{Delivery: claim, Listing: domain.Listing{RentalPeriod: "long", Rooms: 2, PriceEUR: 100,
		Address: "Mitte, Berlin", URL: claim.URL, ExternalID: "1"}, SentAt: time.Now(), ParseStatus: "parsed", TelegramID: claim.TelegramID,
		Filter: &domain.ApartmentFilter{ID: uuid.New()}})
	claim.Notification = n
	claim.Attempts++
	return claim, err
}

func (s *runtimeDeliveryStore) Finish(context.Context, domain.NotificationDelivery, domain.DeliveryResult) error {
	return nil
}

func TestRuntimeStopsOnDeliveryUnauthorized(t *testing.T) {
	r, client, _, _ := newRuntime(t, 1, 1)
	client.errors = []error{bot.ErrorUnauthorized}
	client.start = func(ctx context.Context) { <-ctx.Done() }
	store := &runtimeDeliveryStore{claim: domain.NotificationDelivery{Notification: domain.Notification{
		ID: uuid.New(), UserID: uuid.New(), TelegramID: "42", URL: "https://example.com/1", ExpiresAt: time.Now().Add(time.Minute),
	}}}
	r.ConfigureNotifications(store, bytes.NewReader(make([]byte, 64)))
	if err := r.Run(t.Context()); err == nil || !strings.Contains(err.Error(), "TELEGRAM_BOT_TOKEN") {
		t.Fatal("delivery failure did not stop polling", err)
	}
}
