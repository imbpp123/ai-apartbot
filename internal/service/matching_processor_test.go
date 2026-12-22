package service

import (
	"bytes"
	"context"
	"errors"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"apartbot/internal/domain"
)

type matchingStoreStub struct {
	listings      []domain.MatchingListing
	subscriptions []domain.Subscription
	notifications []domain.Notification
	err           error
	calls         int
	accountID     int64
	source        string
	notBefore     time.Time
}

func (s *matchingStoreStub) MatchBatch(_ context.Context, accountID int64, source string, notBefore time.Time,
	prepare func([]domain.MatchingListing, []domain.Subscription) ([]domain.Notification, error)) (bool, error) {
	s.calls++
	s.accountID, s.source, s.notBefore = accountID, source, notBefore
	if s.err != nil {
		return false, s.err
	}
	if s.calls > 1 {
		return false, nil
	}
	var err error
	s.notifications, err = prepare(s.listings, s.subscriptions)
	return err == nil, err
}

func matchingFixture(now time.Time) (*MatchingProcessor, *matchingStoreStub) {
	store := &matchingStoreStub{
		listings: []domain.MatchingListing{{Listing: domain.Listing{ID: uuid.New(), SourceMessageID: uuid.New(),
			RentalPeriod: "long", Rooms: 2.5, PriceEUR: 1200, Address: "Friedenau, Berlin", Localities: []string{"Friedenau"}, URL: "https://example.com/1", ExternalID: "1"}, SentAt: now}},
		subscriptions: []domain.Subscription{{UserID: uuid.New(), TelegramID: "42", Filter: domain.ApartmentFilter{ID: uuid.New(), NotificationLanguage: "ru"}}},
	}
	processor := NewMatchingProcessor(store, bytes.NewReader(make([]byte, 256)))
	processor.now = func() time.Time { return now }
	return processor, store
}

func TestMatchingProcessorPreparesNotifications(t *testing.T) {
	now := time.Unix(1700000000, 0).UTC()
	p, store := matchingFixture(now)
	store.subscriptions[0].Filter.Rooms = &domain.RoomFilter{Min: intPtr(2), Max: intPtr(3)}
	if err := p.Process(t.Context(), 7, "user:42"); err != nil {
		t.Fatal(err)
	}
	if store.calls != 2 || store.accountID != 7 || store.source != "user:42" || !store.notBefore.Equal(now.Add(-domain.SourceMessageMaxAge)) || len(store.notifications) != 1 {
		t.Fatal("wrong matching scope or notifications", store)
	}
	n := store.notifications[0]
	if n.ID.Version() != 4 || n.ID.Variant() != uuid.RFC4122 || n.UserID != store.subscriptions[0].UserID || n.ListingID != store.listings[0].Listing.ID ||
		n.TelegramID != "42" || n.URL != store.listings[0].Listing.URL || n.Status != "pending" || !n.CreatedAt.Equal(now) || !n.ExpiresAt.Equal(now.Add(domain.SourceMessageMaxAge)) || !strings.HasPrefix(n.Text, "🏠 2.5 комн. · €1200\n") {
		t.Fatal("notification data was lost", n)
	}
	*store.subscriptions[0].Filter.Rooms.Min = 9
	if *n.FilterSnapshot.Rooms.Min != 2 {
		t.Fatal("notification shares filter pointers")
	}
}

func TestMatchingProcessorSkipsNonMatches(t *testing.T) {
	now := time.Unix(1700000000, 0).UTC()
	for _, mode := range []string{"mismatch", "unknown locality", "invalid legacy filter", "expired", "no subscribers"} {
		t.Run(mode, func(t *testing.T) {
			p, store := matchingFixture(now)
			switch mode {
			case "mismatch":
				store.subscriptions[0].Filter.Price = &domain.IntRange{Max: intPtr(1200)}
			case "unknown locality":
				store.listings[0].Listing.Localities = nil
				store.subscriptions[0].Filter.Location = []string{"Mitte"}
			case "invalid legacy filter":
				store.subscriptions[0].Filter.Rooms = &domain.RoomFilter{Min: intPtr(2), Max: intPtr(2)}
			case "expired":
				store.listings[0].SentAt = now.Add(-domain.SourceMessageMaxAge - time.Nanosecond)
			case "no subscribers":
				store.subscriptions = nil
			}
			p.random = bytes.NewReader(nil)
			if err := p.Process(t.Context(), 7, "user:42"); err != nil || len(store.notifications) != 0 {
				t.Fatal("skipped listing produced a notification or consumed an ID", store.notifications, err)
			}
		})
	}
}

func TestMatchingProcessorIgnoresArea(t *testing.T) {
	for _, mode := range []string{"unknown", "below minimum", "invalid area range"} {
		t.Run(mode, func(t *testing.T) {
			p, store := matchingFixture(time.Now())
			store.subscriptions[0].Filter.Space = &domain.IntRange{Min: intPtr(65)}
			area := 45.5
			if mode != "unknown" {
				store.listings[0].Listing.Area = &area
			}
			if mode == "invalid area range" {
				store.subscriptions[0].Filter.Space.Max = intPtr(65)
			}
			if err := p.Process(t.Context(), 7, "user:42"); err != nil || len(store.notifications) != 1 {
				t.Fatal("area prevented a notification", store.notifications, err)
			}
			if strings.Contains(store.notifications[0].Text, "Площадь") {
				t.Fatal("notification exposed area")
			}
		})
	}
}

func TestMatchingProcessorErrorsAndCancellation(t *testing.T) {
	p, store := matchingFixture(time.Now())
	failure := errors.New("database failed")
	store.err = failure
	if err := p.Process(t.Context(), 7, "source"); !errors.Is(err, failure) {
		t.Fatal("storage error lost", err)
	}
	p, _ = matchingFixture(time.Now())
	p.random = bytes.NewReader(nil)
	if err := p.Process(t.Context(), 7, "source"); !errors.Is(err, io.EOF) {
		t.Fatal("ID error lost", err)
	}
	p, store = matchingFixture(time.Now())
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := p.Process(ctx, 7, "source"); !errors.Is(err, context.Canceled) || store.calls != 0 {
		t.Fatal("cancellation ignored", err)
	}
}

func TestMatchingProcessorRechecksFreshness(t *testing.T) {
	now := time.Unix(1700000000, 0).UTC()
	p, store := matchingFixture(now)
	store.listings[0].SentAt = now.Add(-domain.SourceMessageMaxAge)
	if err := p.Process(t.Context(), 7, "source"); err != nil || len(store.notifications) != 1 {
		t.Fatal("five-minute boundary was excluded", err)
	}
	p, store = matchingFixture(now)
	calls := 0
	p.now = func() time.Time {
		calls++
		if calls == 1 {
			return now
		}
		return now.Add(domain.SourceMessageMaxAge + time.Nanosecond)
	}
	if err := p.Process(t.Context(), 7, "source"); err != nil || len(store.notifications) != 0 {
		t.Fatal("listing expired while loading filters", err)
	}
}

func TestMatchingProcessorKeepsWebNotificationsLonger(t *testing.T) {
	now := time.Unix(1700000000, 0).UTC()
	p, store := matchingFixture(now)
	if err := p.Process(t.Context(), domain.WebOfferAccountID, "covivio"); err != nil {
		t.Fatal(err)
	}
	if len(store.notifications) != 1 || !store.notifications[0].ExpiresAt.Equal(now.Add(domain.WebNotificationMaxAge)) {
		t.Fatal("web notification has a wrong deadline", store.notifications)
	}
}
