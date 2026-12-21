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

	"apartbot/internal/adapters/berlinflats"
	"apartbot/internal/domain"
)

type acceptanceStoreStub struct {
	message domain.SourceMessage
	user    domain.User
	filter  *domain.ApartmentFilter
	result  domain.AcceptanceResult
	calls   int
	err     error
}

func (s *acceptanceStoreStub) AcceptanceBatch(_ context.Context, _ int64, _ string, _ time.Time,
	prepare func(domain.SourceMessage, domain.User, *domain.ApartmentFilter) (domain.AcceptanceResult, error)) (bool, error) {
	s.calls++
	if s.err != nil || s.calls > 1 {
		return false, s.err
	}
	var err error
	s.result, err = prepare(s.message, s.user, s.filter)
	return err == nil, err
}

func acceptanceFixture() (*AcceptanceProcessor, *acceptanceStoreStub) {
	store := &acceptanceStoreStub{
		message: domain.SourceMessage{ID: uuid.New(), AccountID: 7, Source: "channel:42", MessageID: 13, SentAt: time.Now(),
			Text: "Long term: 2.5 rooms for €950 flat offering at Prenzlauer Berg, Berlin. https://www.immobilienscout24.de/expose/123"},
		user:   domain.User{ID: uuid.New(), TelegramID: "7"},
		filter: &domain.ApartmentFilter{ID: uuid.New(), Rooms: &domain.RoomFilter{Min: intPtr(2), Max: intPtr(3)}},
	}
	p := NewAcceptanceProcessor(store, berlinflats.Parser{}, bytes.NewReader(make([]byte, 256)))
	return p, store
}

func TestAcceptanceReportsEveryOutcome(t *testing.T) {
	for _, tc := range []struct{ mode, status, reason string }{
		{"match", "matched", ""},
		{"price", "not_matched", "price"},
		{"area", "matched", ""},
		{"invalid filter", "insufficient_data", "invalid_filter"},
		{"no filter", "insufficient_data", "no_active_filter"},
		{"unknown text", "parse_error", "unknown_format"},
		{"control", "ignored", "not_listing"},
	} {
		t.Run(tc.mode, func(t *testing.T) {
			p, store := acceptanceFixture()
			switch tc.mode {
			case "price":
				store.filter.Price = &domain.IntRange{Max: intPtr(900)}
			case "area":
				store.filter.Space = &domain.IntRange{Min: intPtr(65)}
			case "invalid filter":
				store.filter.Rooms.Max = intPtr(2)
			case "no filter":
				store.filter = nil
			case "unknown text":
				store.message.Text = "Unrecognized text"
			case "control":
				store.message.Text = "Rental period: long term"
			}
			if err := p.Process(t.Context(), 7, "channel:42"); err != nil {
				t.Fatal(err)
			}
			n := store.result.Notification
			if strings.Contains(n.Text, "Новое объявление") || strings.Contains(n.Text, "https://www.immobilienscout24.de/expose/123") {
				t.Fatal("acceptance listing has a heading or plain URL", n.Text)
			}
			if n.Kind != "acceptance" || n.SourceMessageID != store.message.ID || n.UserID != store.user.ID || n.TelegramID != "7" ||
				n.AcceptanceStatus != tc.status || n.AcceptanceReason != tc.reason || !strings.Contains(n.Text, "#13") || !strings.Contains(n.Text, tc.status) || n.ID.Version() != 4 {
				t.Fatal("wrong acceptance report", n)
			}
		})
	}
}

func TestAcceptanceExplainsLocalityResults(t *testing.T) {
	for _, tc := range []struct {
		address, status, reason, explanation string
	}{
		{"Prenzlauer Berg", "matched", "", ""},
		{"Weißensee", "not_matched", "locality", "часть района не входит в выбранные"},
		{"Pankow", "insufficient_data", "unknown_locality", "часть района не определена"},
	} {
		t.Run(tc.address, func(t *testing.T) {
			processor, store := acceptanceFixture()
			store.filter.Location = []string{"Prenzlauer Berg"}
			store.message.Text = strings.Replace(store.message.Text, "Prenzlauer Berg", tc.address, 1)
			if err := processor.Process(t.Context(), 7, "channel:42"); err != nil {
				t.Fatal(err)
			}
			report := store.result.Notification
			if report.AcceptanceStatus != tc.status || report.AcceptanceReason != tc.reason || !strings.Contains(report.Text, tc.explanation) {
				t.Fatal("wrong locality acceptance report", report)
			}
		})
	}
}

func TestAcceptanceIgnoresAreaAndKeepsStoredValue(t *testing.T) {
	p, store := acceptanceFixture()
	store.filter.Space = &domain.IntRange{Min: intPtr(65), Max: intPtr(65)}
	store.message.Payload = []byte(`{"Media":{"Webpage":{"URL":"https://www.immobilienscout24.de/expose/123","Description":"2.5 Zimmer - 45.5 qm"}}}`)
	if err := p.Process(t.Context(), 7, "channel:42"); err != nil {
		t.Fatal(err)
	}
	if n := store.result.Notification; n.AcceptanceStatus != "matched" || !strings.Contains(n.Text, "\n\n🏠 2.5 комн. · 46 м² · €") {
		t.Fatal("area affected acceptance report", n)
	}
	if listing := store.result.ParseResult.Listing; listing == nil || listing.Area == nil || *listing.Area != 45.5 {
		t.Fatal("parsed area was lost", listing)
	}
}

func TestAcceptanceErrorsAndFreshness(t *testing.T) {
	for _, stage := range []string{"store", "random", "expired", "cancelled"} {
		p, store := acceptanceFixture()
		failure := errors.New("database failed")
		ctx := t.Context()
		switch stage {
		case "store":
			store.err = failure
		case "random":
			p.random, failure = bytes.NewReader(nil), io.EOF
		case "expired":
			store.message.SentAt, failure = time.Now().Add(-6*time.Minute), domain.ErrNotificationExpired
		case "cancelled":
			var cancel context.CancelFunc
			ctx, cancel = context.WithCancel(ctx)
			cancel()
			failure = context.Canceled
		}
		if err := p.Process(ctx, 7, "channel:42"); !errors.Is(err, failure) {
			t.Fatal("acceptance failure was lost", stage, err)
		}
	}
}

func TestAcceptanceDeliveryChecksOwnerAndRefreshesReport(t *testing.T) {
	p, store := acceptanceFixture()
	if err := p.Process(t.Context(), 7, "channel:42"); err != nil {
		t.Fatal(err)
	}
	n := store.result.Notification
	state := domain.DeliveryState{Delivery: domain.NotificationDelivery{Notification: n}, Listing: *store.result.ParseResult.Listing,
		SentAt: store.message.SentAt, ParseStatus: "parsed", SourceAccountID: 7, SourceMessageNumber: 13, TelegramID: "7", Filter: store.filter}
	state.Filter.Price = &domain.IntRange{Max: intPtr(900)}
	updated, err := prepareDelivery(state, time.Now())
	if err != nil || updated.AcceptanceStatus != "not_matched" || updated.AcceptanceReason != "price" {
		t.Fatal("delivery used a stale acceptance result", updated, err)
	}
	state.SourceAccountID = 8
	if _, err := prepareDelivery(state, time.Now()); !errors.Is(err, domain.ErrNotificationCancelled) {
		t.Fatal("acceptance report could reach another account", err)
	}
}
