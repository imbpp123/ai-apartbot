package service

import (
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"

	"apartbot/internal/domain"
)

type deliveryStoreStub struct {
	state        domain.DeliveryState
	claimErr     error
	prepareErr   error
	finishErrors []error
	results      []domain.DeliveryResult
	claims       int
	prepared     int
	expired      int
	failed       int
}

func (s *deliveryStoreStub) Claim(_ context.Context, token uuid.UUID, _ time.Time, until time.Time) (domain.NotificationDelivery, error) {
	s.claims++
	s.state.Delivery.ClaimToken, s.state.Delivery.LeaseUntil = token, until
	return s.state.Delivery, s.claimErr
}

func (s *deliveryStoreStub) CloseStale(context.Context, time.Time) (int, int, error) {
	expired, failed := s.expired, s.failed
	s.expired, s.failed = 0, 0
	return expired, failed, nil
}

func (s *deliveryStoreStub) Prepare(_ context.Context, claim domain.NotificationDelivery, _ time.Time, until time.Time,
	prepare func(domain.DeliveryState) (domain.Notification, error)) (domain.NotificationDelivery, error) {
	s.prepared++
	if s.prepareErr != nil {
		return domain.NotificationDelivery{}, s.prepareErr
	}
	n, err := prepare(s.state)
	if err != nil {
		return domain.NotificationDelivery{}, err
	}
	claim.Notification, claim.LeaseUntil = n, until
	claim.Attempts++
	claim.RecipientEpoch = s.state.Recipient.Epoch
	s.state.Delivery = claim
	return claim, nil
}

func (s *deliveryStoreStub) Finish(_ context.Context, _ domain.NotificationDelivery, result domain.DeliveryResult) error {
	s.results = append(s.results, result)
	if len(s.finishErrors) == 0 {
		return nil
	}
	err := s.finishErrors[0]
	s.finishErrors = s.finishErrors[1:]
	return err
}

type notificationSenderStub struct {
	err         error
	messageID   int
	calls       int
	text        string
	links       []NotificationLink
	bold        *TextSpan
	before      func()
	skipPrepare bool
	deadline    time.Time
}

func (s *notificationSenderStub) SendNotification(ctx context.Context, _ string, prepare func(context.Context) (NotificationMessage, error)) (int, error) {
	s.deadline, _ = ctx.Deadline()
	if s.before != nil {
		s.before()
	}
	if !s.skipPrepare {
		message, err := prepare(ctx)
		if err != nil {
			return 0, err
		}
		s.text, s.links, s.bold = message.Text, message.Links, message.Bold
	}
	s.calls++
	return s.messageID, s.err
}

func TestDeliveryRefreshesLinksAfterWaiting(t *testing.T) {
	p, store, sender, _ := deliveryFixture()
	sender.before = func() {
		store.state.Listing.Address = "Pankow, Berlin"
		store.state.Filter.NotificationLanguage = "de"
	}
	if _, err := p.ProcessOne(t.Context()); err != nil {
		t.Fatal(err)
	}
	if len(sender.links) != 2 || sender.links[0].Text != "🔗 Angebot" || sender.links[0].URL != "https://example.com/1" ||
		sender.links[1].URL != "https://www.google.com/maps/search/?api=1&query=Pankow%2C+Berlin" {
		t.Fatal("notification links used old listing data or language", sender.links)
	}
}

func deliveryFixture() (*NotificationDelivery, *deliveryStoreStub, *notificationSenderStub, time.Time) {
	now := time.Now().UTC()
	listing := domain.Listing{ID: uuid.New(), SourceMessageID: uuid.New(), RentalPeriod: "long", Rooms: 2.5, PriceEUR: 1200,
		Address: "Friedenau, Berlin", Localities: []string{"Friedenau"}, URL: "https://example.com/1", ExternalID: "1"}
	store := &deliveryStoreStub{state: domain.DeliveryState{
		Delivery: domain.NotificationDelivery{Notification: domain.Notification{ID: uuid.New(), UserID: uuid.New(), ListingID: listing.ID,
			TelegramID: "42", URL: listing.URL, Text: "Old text", CreatedAt: now, ExpiresAt: now.Add(domain.SourceMessageMaxAge), Status: "sending"}},
		Listing: listing, SentAt: now, SourceAccountID: 7, ParseStatus: "parsed", TelegramID: "42", Recipient: domain.TelegramRecipient{Epoch: 2},
		Filter: &domain.ApartmentFilter{ID: uuid.New(), Rooms: &domain.RoomFilter{Min: intPtr(2), Max: intPtr(3)}, NotificationLanguage: "ru"},
	}}
	sender := &notificationSenderStub{messageID: 123}
	p := NewNotificationDelivery(store, sender, bytes.NewReader(make([]byte, 1024)))
	p.now = func() time.Time { return now }
	p.pause = func(context.Context, time.Duration) error { return nil }
	return p, store, sender, now
}

func TestNotificationDeliverySuccessAndResultRetry(t *testing.T) {
	p, store, sender, now := deliveryFixture()
	store.finishErrors = []error{errors.New("database unavailable"), nil}
	worked, err := p.ProcessOne(t.Context())
	if err != nil || !worked || sender.calls != 1 || store.prepared != 1 || len(store.results) != 2 || store.results[1].Status != "sent" || store.results[1].MessageID != 123 {
		t.Fatal("delivery or result retry failed", worked, err, store.results)
	}
	if sender.text != "🏠 2.5 комн. · €1200\n📍 Friedenau\nFriedenau, Berlin" || store.state.Delivery.Attempts != 1 || store.state.Delivery.RecipientEpoch != 2 ||
		store.state.Delivery.FilterSnapshot.ID != store.state.Filter.ID {
		t.Fatal("fresh text, attempt or snapshot was lost", sender.text)
	}
	if sender.bold == nil || *sender.bold != (TextSpan{Offset: 0, Length: notificationUnits("🏠 2.5 комн. · €1200")}) {
		t.Fatal("card line is not bold", sender.bold)
	}
	if !sender.deadline.Equal(now.Add(notificationLease)) {
		t.Fatal("request can outlive its claim", sender.deadline)
	}
}

func TestDeliveryOutcomeKeepsKnownResultAfterExpiry(t *testing.T) {
	now := time.Now().UTC()
	claim := domain.NotificationDelivery{Notification: domain.Notification{ExpiresAt: now.Add(-time.Second)}}
	if result, _ := deliveryOutcome(claim, now, 77, nil); result.Status != "sent" {
		t.Fatal("acknowledged send was marked expired", result)
	}
	if result, _ := deliveryOutcome(claim, now, 0, &DeliveryError{Code: "forbidden"}); result.ErrorCode != "forbidden" {
		t.Fatal("expiry hid a recipient block", result)
	}
}

func TestDeliveryIgnoresAreaAndReplacesOldText(t *testing.T) {
	for _, mode := range []string{"unknown", "below minimum", "invalid area range"} {
		t.Run(mode, func(t *testing.T) {
			p, store, sender, _ := deliveryFixture()
			store.state.Delivery.Text = "Old notification\nПлощадь: 65 m²"
			sender.before = func() {
				store.state.Filter.Space = &domain.IntRange{Min: intPtr(65)}
				area := 45.5
				if mode != "unknown" {
					store.state.Listing.Area = &area
				}
				if mode == "invalid area range" {
					store.state.Filter.Space.Max = intPtr(65)
				}
			}
			if _, err := p.ProcessOne(t.Context()); err != nil || sender.calls != 1 || len(store.results) != 1 || store.results[0].Status != "sent" {
				t.Fatal("area cancelled delivery", err, store.results)
			}
			if strings.Contains(sender.text, "Площадь") || strings.Contains(sender.text, "Old notification") {
				t.Fatal("old area text reached the sender", sender.text)
			}
		})
	}
}

func TestDeliveryRechecksAfterWaiting(t *testing.T) {
	for _, reason := range []string{"expired", "stale source", "review", "no filter", "blocked", "recipient changed", "URL changed", "filter changed", "missing area", "invalid filter", "fresh data"} {
		t.Run(reason, func(t *testing.T) {
			p, store, sender, now := deliveryFixture()
			sender.before = func() {
				switch reason {
				case "expired":
					p.now = func() time.Time { return now.Add(6 * time.Minute) }
				case "stale source":
					store.state.SentAt = now.Add(-6 * time.Minute)
				case "review":
					store.state.ParseStatus = "review"
				case "no filter":
					store.state.Filter = nil
				case "blocked":
					store.state.Recipient.Blocked = true
				case "recipient changed":
					store.state.TelegramID = "43"
				case "URL changed":
					store.state.Listing.URL += "2"
				case "filter changed":
					store.state.Filter.Price = &domain.IntRange{Max: intPtr(1200)}
				case "missing area":
					store.state.Filter.Space = &domain.IntRange{Min: intPtr(50)}
				case "invalid filter":
					store.state.Filter.Rooms.Max = intPtr(2)
				case "fresh data":
					store.state.Listing.PriceEUR = 1300
					store.state.Filter.NotificationLanguage = "de"
				}
			}
			if _, err := p.ProcessOne(t.Context()); err != nil || len(store.results) != 1 {
				t.Fatal("delivery validation failed", err, store.results)
			}
			want := "cancelled"
			if reason == "expired" || reason == "stale source" {
				want = "expired"
			}
			if reason == "fresh data" {
				want = "sent"
				if sender.calls != 1 || !strings.HasPrefix(sender.text, "🏠 2.5 Zi. · €1300\n") {
					t.Fatal("changed data was not refreshed", sender.text)
				}
			} else if reason == "missing area" {
				want = "sent"
				if sender.calls != 1 || strings.Contains(sender.text, "Площадь") {
					t.Fatal("listing without area was not sent", sender.text)
				}
			} else if sender.calls != 0 {
				t.Fatal("invalid notification was sent")
			}
			if store.results[0].Status != want {
				t.Fatal("wrong final status", store.results)
			}
		})
	}
}

func TestDeliveryErrors(t *testing.T) {
	for _, tc := range []struct {
		code     string
		attempts int
		status   string
		delay    time.Duration
	}{
		{"temporary", 0, "pending", 2 * time.Second},
		{"temporary", 1, "pending", 10 * time.Second},
		{"temporary", 2, "pending", 30 * time.Second},
		{"temporary", 3, "pending", time.Minute},
		{"temporary", domain.MaxDeliveryAttempts - 1, "failed", 0},
		{"rate_limited", 0, "pending", 7 * time.Second},
		{"forbidden", 0, "failed", 0},
		{"invalid_request", 0, "failed", 0},
		{"invalid_recipient", 0, "failed", 0},
		{"message_too_long", 0, "failed", 0},
		{"unauthorized", 0, "failed", 0},
	} {
		t.Run(fmt.Sprint(tc.code, tc.attempts), func(t *testing.T) {
			p, store, sender, now := deliveryFixture()
			store.state.Delivery.Attempts = tc.attempts
			sender.err = &DeliveryError{Code: tc.code, RetryAfter: 7 * time.Second}
			_, err := p.ProcessOne(t.Context())
			if (err != nil) != (tc.code == "unauthorized") || len(store.results) != 1 || store.results[0].Status != tc.status {
				t.Fatal("wrong send error result", err, store.results)
			}
			if tc.delay > 0 && !store.results[0].NextAttemptAt.Equal(now.Add(tc.delay)) {
				t.Fatal("wrong retry time", store.results[0])
			}
		})
	}
	p, store, sender, _ := deliveryFixture()
	sender.err = &DeliveryError{Code: "rate_limited", RetryAfter: time.Hour}
	if _, err := p.ProcessOne(t.Context()); err != nil || store.results[0].Status != "expired" {
		t.Fatal("retry was scheduled after expiry", err)
	}
}

func TestDeliveryStorageErrorsAndCancellation(t *testing.T) {
	for _, stage := range []string{"claim", "prepare", "lost claim", "before prepare", "no work", "random", "cancelled"} {
		t.Run(stage, func(t *testing.T) {
			p, store, sender, _ := deliveryFixture()
			failure := errors.New("database failed")
			ctx := t.Context()
			switch stage {
			case "claim":
				store.claimErr = failure
			case "prepare":
				store.prepareErr = failure
			case "lost claim":
				store.prepareErr, failure = domain.ErrDeliveryLost, domain.ErrDeliveryLost
			case "before prepare":
				sender.skipPrepare, sender.err = true, failure
			case "no work":
				store.claimErr, failure = domain.ErrNoNotification, nil
			case "random":
				p.random, failure = bytes.NewReader(nil), io.EOF
			case "cancelled":
				var cancel context.CancelFunc
				ctx, cancel = context.WithCancel(ctx)
				cancel()
				failure = context.Canceled
			}
			_, err := p.ProcessOne(ctx)
			if !errors.Is(err, failure) || len(store.results) != 0 {
				t.Fatal("storage error caused a send or final result", err, store.results)
			}
		})
	}
}

func TestDeliveryRunStopsOnBadTokenAndCancellation(t *testing.T) {
	p, _, sender, _ := deliveryFixture()
	sender.err = &DeliveryError{Code: "unauthorized"}
	if err := p.Run(t.Context()); err == nil || !strings.Contains(err.Error(), "TELEGRAM_BOT_TOKEN") {
		t.Fatal("bad token did not stop delivery", err)
	}
	p, store, _, _ := deliveryFixture()
	store.claimErr = domain.ErrNoNotification
	ctx, cancel := context.WithCancel(t.Context())
	p.pause = func(context.Context, time.Duration) error {
		cancel()
		return context.Canceled
	}
	if err := p.Run(ctx); !errors.Is(err, context.Canceled) || store.claims != 1 {
		t.Fatal("idle loop ignored shutdown", err)
	}
}

func TestDeliveryLostResultAndShutdownSave(t *testing.T) {
	p, store, _, _ := deliveryFixture()
	store.finishErrors = []error{domain.ErrDeliveryLost}
	if _, err := p.ProcessOne(t.Context()); err != nil || len(store.results) != 1 {
		t.Fatal("lost completion was retried", err)
	}
	p, store, sender, _ := deliveryFixture()
	ctx, cancel := context.WithCancel(t.Context())
	sender.before = cancel
	if _, err := p.ProcessOne(ctx); err != nil || store.results[0].Status != "sent" {
		t.Fatal("known successful result was not saved on shutdown", err)
	}
}

func TestWebNotificationsLiveLonger(t *testing.T) {
	for _, tc := range []struct {
		accountID int64
		age       time.Duration
		status    string
	}{
		{7, 6 * time.Minute, "expired"},
		{domain.WebOfferAccountID, 6 * time.Minute, "sent"},
		{domain.WebOfferAccountID, 61 * time.Minute, "expired"},
	} {
		p, store, _, now := deliveryFixture()
		store.state.SourceAccountID = tc.accountID
		store.state.SentAt = now.Add(-tc.age)
		store.state.Delivery.ExpiresAt = now.Add(time.Hour)
		if _, err := p.ProcessOne(t.Context()); err != nil || store.results[0].Status != tc.status {
			t.Fatal("wrong notification lifetime", tc, err, store.results)
		}
	}
}

func TestDeliveryReportsLosses(t *testing.T) {
	var output bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&output, nil)))
	t.Cleanup(func() { slog.SetDefault(previous) })

	p, store, sender, now := deliveryFixture()
	clock := now
	p.now = func() time.Time { return clock }
	checks := []struct{ expired, failed int }{{3, 0}, {0, 2}, {0, 0}, {1, 0}}
	pauses := 0
	p.pause = func(context.Context, time.Duration) error {
		pauses++
		if pauses == len(checks) {
			return context.Canceled
		}

		store.expired, store.failed = checks[pauses].expired, checks[pauses].failed
		clock = clock.Add(30 * time.Minute)
		return nil
	}
	store.expired = checks[0].expired
	if err := p.Watch(t.Context()); !errors.Is(err, context.Canceled) {
		t.Fatal("watch did not stop", err)
	}

	var got []string
	for line := range strings.Lines(output.String()) {
		fields := strings.Fields(line)
		got = append(got, fields[1]+" "+strings.Join(fields[len(fields)-2:], " "))
	}
	want := []string{"level=ERROR reason=expired count=3", "level=WARN reason=attempts_exhausted count=2", "level=ERROR reason=expired count=1"}
	if !slices.Equal(got, want) {
		t.Fatal("wrong loss reports", got)
	}

	clock = now
	output.Reset()
	sender.err = &DeliveryError{Code: "forbidden"}
	if _, err := p.ProcessOne(t.Context()); err != nil || output.Len() != 0 {
		t.Fatal("a blocked user was reported as a loss", err, output.String())
	}
	sender.err = &DeliveryError{Code: "invalid_request"}
	if _, err := p.ProcessOne(t.Context()); err != nil || !strings.Contains(output.String(), "reason=invalid_request count=1") {
		t.Fatal("a failed notification was not reported", err, output.String())
	}
}

type claimOverlapStore struct {
	deliveryStoreStub
	active  atomic.Int32
	overlap atomic.Bool
}

func (s *claimOverlapStore) Claim(context.Context, uuid.UUID, time.Time, time.Time) (domain.NotificationDelivery, error) {
	if s.active.Add(1) > 1 {
		s.overlap.Store(true)
	}
	time.Sleep(time.Millisecond)
	s.active.Add(-1)

	return domain.NotificationDelivery{}, domain.ErrNoNotification
}

func TestDeliveryClaimsDoNotOverlap(t *testing.T) {
	store := &claimOverlapStore{}
	p := NewNotificationDelivery(store, &notificationSenderStub{}, rand.Reader)
	var workers sync.WaitGroup
	for range 4 {
		workers.Go(func() {
			for range 5 {
				if _, err := p.ProcessOne(t.Context()); err != nil {
					t.Error(err)
				}
			}
		})
	}
	workers.Wait()

	if store.overlap.Load() {
		t.Fatal("two workers claimed at the same time")
	}
}
