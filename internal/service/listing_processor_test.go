package service

import (
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"apartbot/internal/domain"
)

var listingTestNow = time.Date(2026, time.November, 2, 12, 0, 0, 0, time.UTC)

func newTestListingProcessor(store ListingStore, parsers map[string]ListingParser, random io.Reader) *ListingProcessor {
	processor := NewListingProcessor(store, parsers, random)
	processor.now = func() time.Time { return listingTestNow }
	return processor
}

type listingStoreStub struct {
	pages                 [][]domain.SourceMessage
	results               []domain.ListingParseResult
	readErr, saveErr      error
	saveErrs              map[uuid.UUID]error
	reads                 int
	name, version, source string
	accountID             int64
	cancel                context.CancelFunc
	notBefore             time.Time
}

func (s *listingStoreStub) ReadPending(_ context.Context, accountID int64, source, name, version string, notBefore time.Time) ([]domain.SourceMessage, error) {
	s.notBefore = notBefore
	s.accountID, s.source, s.name, s.version = accountID, source, name, version
	index := s.reads
	s.reads++
	if s.readErr != nil || index >= len(s.pages) {
		return nil, s.readErr
	}
	messages := append([]domain.SourceMessage(nil), s.pages[index]...)
	for i := range messages {
		if messages[i].SentAt.IsZero() {
			messages[i].SentAt = listingTestNow
		}
	}
	return messages, nil
}

func (s *listingStoreStub) SaveResult(_ context.Context, result domain.ListingParseResult) error {
	if s.saveErr != nil {
		return s.saveErr
	}
	if err := s.saveErrs[result.SourceMessageID]; err != nil {
		return err
	}
	s.results = append(s.results, result)
	if s.cancel != nil {
		s.cancel()
	}
	return nil
}

type listingParserStub struct {
	err     error
	invalid bool
	calls   int
}

func (*listingParserStub) Version() string {
	return "v1"
}

func (p *listingParserStub) Parse(domain.SourceMessage) (domain.Listing, error) {
	p.calls++
	listing := domain.Listing{RentalPeriod: "long", Rooms: 3.5, PriceEUR: 1200, Address: "Berlin", URL: "https://example.com", ExternalID: "123"}
	if p.invalid {
		listing.Rooms = 0
	}
	return listing, p.err
}

func TestListingProcessorRoutesSourcesAndPages(t *testing.T) {
	first, second := uuid.New(), uuid.New()
	store := &listingStoreStub{pages: [][]domain.SourceMessage{{{ID: first}}, {{ID: second}}}}
	parser := &listingParserStub{}
	registry := map[string]ListingParser{"BerlinFlatsBot": parser}
	processor := newTestListingProcessor(store, registry, rand.Reader)
	delete(registry, "BerlinFlatsBot")
	if err := processor.Process(t.Context(), " @BERLINFLATSBOT ", 7, "user:42"); err != nil {
		t.Fatal(err)
	}
	if parser.calls != 2 || store.reads != 3 || len(store.results) != 2 || store.name != "berlinflatsbot" || store.version != "v1" || store.accountID != 7 || store.source != "user:42" {
		t.Fatal("wrong routing, pagination or parser registration", store, parser.calls)
	}
	for i, id := range []uuid.UUID{first, second} {
		result := store.results[i]
		if result.Status != "parsed" || result.SourceMessageID != id || result.Listing == nil || result.Listing.SourceMessageID != id {
			t.Fatal("listing lost its source", result)
		}
		if result.ID.Version() != 4 || result.Listing.ID.Version() != 4 || result.ID == result.Listing.ID {
			t.Fatal("entity IDs were not generated before saving", result)
		}
	}
	if err := processor.Process(t.Context(), "OtherBot", 7, "user:99"); err != nil || store.reads != 3 {
		t.Fatal("unknown source used a different parser", err)
	}
}

func TestListingProcessorPersistsReview(t *testing.T) {
	for _, tc := range []struct {
		name   string
		parser listingParserStub
		code   string
	}{
		{"known error", listingParserStub{err: &domain.ListingParseError{Code: "invalid_rooms", Reason: "rooms are outside the supported range"}}, "invalid_rooms"},
		{"unexpected error", listingParserStub{err: errors.New("private message text")}, "invalid_listing"},
		{"invalid output", listingParserStub{invalid: true}, "invalid_listing"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			id := uuid.New()
			store := &listingStoreStub{pages: [][]domain.SourceMessage{{{ID: id}}}}
			processor := newTestListingProcessor(store, map[string]ListingParser{"BerlinFlatsBot": &tc.parser}, rand.Reader)
			if err := processor.Process(t.Context(), "BerlinFlatsBot", 7, "user:42"); err != nil || len(store.results) != 1 {
				t.Fatal("review was not saved", err)
			}
			result := store.results[0]
			if result.ID.Version() != 4 || result.Status != "review" || result.ReasonCode != tc.code || result.Reason == "" || result.Reason == "private message text" || result.Listing != nil || result.SourceMessageID != id {
				t.Fatal("wrong review result", result)
			}
		})
	}
}

func TestListingProcessorIDGenerationErrors(t *testing.T) {
	for _, tc := range []struct {
		name  string
		bytes int
	}{
		{"result ID", 0},
		{"listing ID", 16},
	} {
		t.Run(tc.name, func(t *testing.T) {
			store := &listingStoreStub{pages: [][]domain.SourceMessage{{{ID: uuid.New()}}}}
			processor := newTestListingProcessor(store, map[string]ListingParser{"bot": &listingParserStub{}}, bytes.NewReader(make([]byte, tc.bytes)))
			if err := processor.Process(t.Context(), "bot", 7, "user:42"); !errors.Is(err, io.EOF) || len(store.results) != 0 {
				t.Fatal("ID generation failure reached storage or was hidden", err)
			}
		})
	}
}

func TestListingProcessorReviewNeedsOnlyOneID(t *testing.T) {
	store := &listingStoreStub{pages: [][]domain.SourceMessage{{{ID: uuid.New()}}}}
	parser := &listingParserStub{err: &domain.ListingParseError{Code: "unknown_format", Reason: "unknown format"}}
	processor := newTestListingProcessor(store, map[string]ListingParser{"bot": parser}, bytes.NewReader(make([]byte, 16)))
	if err := processor.Process(t.Context(), "bot", 7, "user:42"); err != nil || len(store.results) != 1 || store.results[0].ID.Version() != 4 || store.results[0].Listing != nil {
		t.Fatal("review generated an unused listing ID", err)
	}
}

func TestListingProcessorIgnoresKnownServiceMessages(t *testing.T) {
	store := &listingStoreStub{pages: [][]domain.SourceMessage{{{ID: uuid.New()}}}}
	parser := &listingParserStub{err: domain.ErrNotListing}
	processor := newTestListingProcessor(store, map[string]ListingParser{"bot": parser}, bytes.NewReader(make([]byte, 16)))
	if err := processor.Process(t.Context(), "bot", 7, "user:42"); err != nil || len(store.results) != 1 {
		t.Fatal("known service message was not recorded", err)
	}
	result := store.results[0]
	if result.Status != "ignored" || result.ReasonCode != "not_listing" || result.Listing != nil || result.ID.Version() != 4 {
		t.Fatal("known service message was sent for review or created a listing", result)
	}
}

func TestListingProcessorStorageErrors(t *testing.T) {
	want := errors.New("storage failed")
	for _, readFails := range []bool{true, false} {
		store := &listingStoreStub{pages: [][]domain.SourceMessage{{{ID: uuid.New()}}}}
		if readFails {
			store.readErr = want
		} else {
			store.saveErr = want
		}
		processor := newTestListingProcessor(store, map[string]ListingParser{"bot": &listingParserStub{}}, rand.Reader)
		if err := processor.Process(t.Context(), "bot", 7, "user:42"); !errors.Is(err, want) || len(store.results) != 0 {
			t.Fatal("storage error was hidden or marked as a parse failure", err)
		}
	}
}

func TestListingProcessorCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	store := &listingStoreStub{pages: [][]domain.SourceMessage{{{ID: uuid.New()}, {ID: uuid.New()}}}, cancel: cancel}
	parser := &listingParserStub{}
	processor := newTestListingProcessor(store, map[string]ListingParser{"bot": parser}, rand.Reader)
	if err := processor.Process(ctx, "bot", 7, "user:42"); !errors.Is(err, context.Canceled) || len(store.results) != 1 || parser.calls != 1 {
		t.Fatal("canceled processing continued", err)
	}
	if err := processor.Process(ctx, "bot", 7, "user:42"); !errors.Is(err, context.Canceled) || store.reads != 1 {
		t.Fatal("canceled processing read storage", err)
	}
}

func TestListingProcessorSkipsStaleMessages(t *testing.T) {
	store := &listingStoreStub{pages: [][]domain.SourceMessage{{
		{ID: uuid.New(), SentAt: listingTestNow.Add(-5*time.Minute - time.Nanosecond)},
		{ID: uuid.New(), SentAt: listingTestNow.Add(-5 * time.Minute)},
	}}}
	parser := &listingParserStub{}
	processor := newTestListingProcessor(store, map[string]ListingParser{"bot": parser}, rand.Reader)
	if err := processor.Process(t.Context(), "bot", 7, "user:42"); err != nil || parser.calls != 1 || len(store.results) != 1 {
		t.Fatal("stale message was parsed or boundary message was skipped", err, parser.calls)
	}
	if !store.notBefore.Equal(listingTestNow.Add(-5 * time.Minute)) {
		t.Fatal("storage did not receive the freshness cutoff", store.notBefore)
	}
}

func TestListingProcessorRechecksAgeAfterLoading(t *testing.T) {
	store := &listingStoreStub{pages: [][]domain.SourceMessage{{{ID: uuid.New(), SentAt: listingTestNow.Add(-5 * time.Minute)}}}}
	parser := &listingParserStub{}
	processor := newTestListingProcessor(store, map[string]ListingParser{"bot": parser}, rand.Reader)
	calls := 0
	processor.now = func() time.Time {
		calls++
		return listingTestNow.Add(time.Duration(calls-1) * time.Nanosecond)
	}
	if err := processor.Process(t.Context(), "bot", 7, "user:42"); err != nil || parser.calls != 0 || len(store.results) != 0 {
		t.Fatal("message that expired after loading was processed", err)
	}
}

type panicParser struct{ listingParserStub }

func (*panicParser) Parse(domain.SourceMessage) (domain.Listing, error) {
	panic("private message text")
}

func recordListingLogs(t *testing.T) *bytes.Buffer {
	t.Helper()
	var output bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&output, nil)))
	t.Cleanup(func() { slog.SetDefault(previous) })

	return &output
}

func TestListingProcessorSurvivesParserPanic(t *testing.T) {
	output := recordListingLogs(t)
	store := &listingStoreStub{pages: [][]domain.SourceMessage{{{ID: uuid.New()}}}}
	processor := newTestListingProcessor(store, map[string]ListingParser{"bot": &panicParser{}}, rand.Reader)
	if err := processor.Process(t.Context(), "bot", 7, "user:42"); err != nil || len(store.results) != 1 || store.results[0].ReasonCode != "parser_panic" {
		t.Fatal("panic was not saved for review", err, store.results)
	}
	if !strings.Contains(output.String(), "source parser panicked") || strings.Contains(output.String(), "private") {
		t.Fatal("wrong panic log", output.String())
	}
}

func TestListingProcessorContinuesAfterSaveError(t *testing.T) {
	bad, good := uuid.New(), uuid.New()
	want := errors.New("value out of range")
	store := &listingStoreStub{pages: [][]domain.SourceMessage{{{ID: bad}, {ID: good}}}, saveErrs: map[uuid.UUID]error{bad: want}}
	processor := newTestListingProcessor(store, map[string]ListingParser{"bot": &listingParserStub{}}, rand.Reader)
	if err := processor.Process(t.Context(), "bot", 7, "user:42"); !errors.Is(err, want) || store.reads != 1 {
		t.Fatal("save error was hidden or repeated at once", err, store.reads)
	}
	if len(store.results) != 1 || store.results[0].SourceMessageID != good {
		t.Fatal("one bad message stopped the others", store.results)
	}
}

func TestListingProcessorAlertsOnDeactivation(t *testing.T) {
	output := recordListingLogs(t)
	store := &listingStoreStub{pages: [][]domain.SourceMessage{{{ID: uuid.New()}}}}
	parser := &listingParserStub{err: domain.ErrSourceDeactivated}
	processor := newTestListingProcessor(store, map[string]ListingParser{"bot": parser}, rand.Reader)
	if err := processor.Process(t.Context(), "bot", 7, "user:42"); err != nil || store.results[0].Status != "ignored" {
		t.Fatal("deactivation was not saved as a service message", err)
	}
	if !strings.Contains(output.String(), "level=ERROR msg=\"source subscription was deactivated\" source=bot") {
		t.Fatal("deactivation was not reported", output.String())
	}
}

func TestListingProcessorAlertsOnSilentSource(t *testing.T) {
	for _, tc := range []struct {
		accountID int64
		want      int
	}{{7, 2}, {domain.WebOfferAccountID, 0}} {
		output := recordListingLogs(t)
		processor := newTestListingProcessor(&listingStoreStub{}, map[string]ListingParser{"bot": &listingParserStub{}}, rand.Reader)
		clock := listingTestNow
		processor.now = func() time.Time { return clock }
		for range 50 {
			if err := processor.Process(t.Context(), "bot", tc.accountID, "source"); err != nil {
				t.Fatal(err)
			}
			clock = clock.Add(time.Hour)
		}
		if got := strings.Count(output.String(), "source gave no listings for a day"); got != tc.want {
			t.Fatalf("got %d alerts in 49 hours, want %d", got, tc.want)
		}
	}
}

func TestListingProcessorAlertsOnUnreadableSource(t *testing.T) {
	output := recordListingLogs(t)
	parser := &listingParserStub{err: &domain.ListingParseError{Code: "unknown_format", Reason: "unknown format"}}
	var page []domain.SourceMessage
	for range unreadLimit - 1 {
		page = append(page, domain.SourceMessage{ID: uuid.New()})
	}
	store := &listingStoreStub{pages: [][]domain.SourceMessage{page, {{ID: uuid.New()}, {ID: uuid.New()}}}}
	processor := newTestListingProcessor(store, map[string]ListingParser{"bot": parser}, rand.Reader)
	if err := processor.Process(t.Context(), "bot", 7, "user:42"); err != nil {
		t.Fatal(err)
	}
	if got := strings.Count(output.String(), "source listings cannot be read"); got != 1 {
		t.Fatalf("got %d alerts, want 1", got)
	}
}
