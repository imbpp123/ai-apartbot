package websource

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"apartbot/internal/domain"
)

type fetcherFake struct {
	results []fetchResult
	calls   int
}

type fetchResult struct {
	offers []domain.WebOffer
	err    error
}

func (f *fetcherFake) Fetch(context.Context) ([]domain.WebOffer, error) {
	result := f.results[min(f.calls, len(f.results)-1)]
	f.calls++
	return result.offers, result.err
}

type storeFake struct {
	keys      map[string]bool
	saved     []domain.SourceMessage
	seen      [][]string
	pruned    int
	err       error
	accountID []int64
}

func (s *storeFake) KnownKeys(_ context.Context, accountID int64, _ string, keys []string) (map[string]bool, error) {
	s.accountID = append(s.accountID, accountID)
	known := map[string]bool{}
	for _, key := range keys {
		if s.keys[key] {
			known[key] = true
		}
	}

	return known, s.err
}

func (s *storeFake) SaveOffers(_ context.Context, _ int64, source string, messages []domain.SourceMessage, seenKeys []string, now time.Time) (int, error) {
	if s.err != nil {
		return 0, s.err
	}

	for _, message := range messages {
		if message.Source != source || !message.SentAt.Equal(now) || message.AccountID != 0 {
			panic("wrong message")
		}

		s.keys[message.ExternalKey] = true
		s.saved = append(s.saved, message)
	}

	s.seen = append(s.seen, seenKeys)
	return len(messages), nil
}

func (s *storeFake) PruneKeys(context.Context, int64, string, time.Time) error {
	s.pruned++
	return s.err
}

func (s *storeFake) PruneExpired(context.Context, int64, string, time.Time) error {
	return s.err
}

type pipelineFake struct {
	calls    []string
	err      error
	failures int
}

func (p *pipelineFake) Process(_ context.Context, parser string, _ int64, source string) error {
	p.calls = append(p.calls, parser+"/"+source)
	if p.failures > 0 {
		p.failures--
		return errors.New("database busy")
	}

	return p.err
}

type logRecorder struct {
	mu      sync.Mutex
	records []string
}

func (r *logRecorder) Enabled(context.Context, slog.Level) bool { return true }

func (r *logRecorder) Handle(_ context.Context, record slog.Record) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	var b bytes.Buffer
	b.WriteString(record.Level.String() + " " + record.Message)
	record.Attrs(func(attr slog.Attr) bool {
		b.WriteString(" " + attr.String())
		return true
	})
	r.records = append(r.records, b.String())
	return nil
}

func (r *logRecorder) WithAttrs([]slog.Attr) slog.Handler { return r }

func (r *logRecorder) WithGroup(string) slog.Handler { return r }

func (r *logRecorder) levels(level string) []string {
	r.mu.Lock()
	defer r.mu.Unlock()

	var found []string
	for _, record := range r.records {
		if strings.HasPrefix(record, level+" ") {
			found = append(found, record)
		}
	}

	return found
}

func recordLogs(t *testing.T) *logRecorder {
	t.Helper()
	recorder := &logRecorder{}
	previous := slog.Default()
	slog.SetDefault(slog.New(recorder))
	t.Cleanup(func() { slog.SetDefault(previous) })
	return recorder
}

func offer(key, payload string) domain.WebOffer {
	return domain.WebOffer{Key: key, Payload: []byte(payload)}
}

// testPoller runs the given number of checks with a fake clock that moves by
// each requested delay.
func testPoller(t *testing.T, fetcher *fetcherFake, store *storeFake, pipeline *pipelineFake, checks int) []time.Duration {
	t.Helper()
	clock := time.Date(2026, time.December, 21, 12, 0, 0, 0, time.UTC)
	poller := NewPoller("stadtundland", fetcher, store, pipeline)
	poller.now = func() time.Time { return clock }
	poller.jitter = func() time.Duration { return 0 }

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	var delays []time.Duration
	poller.wait = func(_ context.Context, delay time.Duration) error {
		delays = append(delays, delay)
		clock = clock.Add(delay)
		if len(delays) == checks {
			cancel()
			return context.Canceled
		}

		return nil
	}

	if err := poller.Run(ctx); !errors.Is(err, context.Canceled) {
		t.Fatal("poller stopped with", err)
	}

	return delays
}

func TestPollerSavesOnlyNewOffers(t *testing.T) {
	recordLogs(t)
	fetcher := &fetcherFake{results: []fetchResult{
		{offers: []domain.WebOffer{offer("a", "{}"), offer("b", "{}"), offer("a", `{"again":1}`)}},
		{offers: []domain.WebOffer{offer("a", "{}"), offer("c", "{}")}},
	}}
	store := &storeFake{keys: map[string]bool{}}
	pipeline := &pipelineFake{}

	delays := testPoller(t, fetcher, store, pipeline, 2)

	var keys []string
	for _, message := range store.saved {
		keys = append(keys, message.ExternalKey)
	}

	if !slices.Equal(keys, []string{"a", "b", "c"}) || string(store.saved[0].Payload) != "{}" {
		t.Fatal("wrong saved offers", keys)
	}

	if len(store.seen) != 2 || !slices.Equal(store.seen[0], []string{"a", "b"}) || !slices.Equal(store.seen[1], []string{"a", "c"}) {
		t.Fatal("wrong seen keys", store.seen)
	}

	if !slices.Equal(pipeline.calls, []string{"stadtundland/stadtundland", "stadtundland/stadtundland"}) || store.pruned != 2 {
		t.Fatal("pipeline or pruning not run", pipeline.calls, store.pruned)
	}

	if !slices.Equal(delays, []time.Duration{5 * time.Minute, 5 * time.Minute}) {
		t.Fatal("wrong interval", delays)
	}
}

func TestPollerSeenOnlyOffersAreNeverSaved(t *testing.T) {
	recordLogs(t)
	fetcher := &fetcherFake{results: []fetchResult{{offers: []domain.WebOffer{offer("a", ""), offer("b", "{}")}}}}
	store := &storeFake{keys: map[string]bool{}}

	testPoller(t, fetcher, store, &pipelineFake{}, 1)

	if len(store.saved) != 1 || store.saved[0].ExternalKey != "b" || !slices.Equal(store.seen[0], []string{"a", "b"}) {
		t.Fatal("seen-only offer was saved or not marked as seen", store.saved, store.seen)
	}
}

func TestPollerBacksOffAndAlertsOncePerHour(t *testing.T) {
	logs := recordLogs(t)
	failure := domain.NewSourceError("http_503", errors.New("HTTP 503 from https://example.com/1050%2F1"))
	results := make([]fetchResult, 0, 12)
	for range 11 {
		results = append(results, fetchResult{err: failure})
	}

	results = append(results, fetchResult{})
	fetcher := &fetcherFake{results: results}

	delays := testPoller(t, fetcher, &storeFake{keys: map[string]bool{}}, &pipelineFake{}, 12)

	want := []time.Duration{10 * time.Minute, 20 * time.Minute, 20 * time.Minute, 20 * time.Minute}
	if !slices.Equal(delays[:4], want) || delays[11] != 5*time.Minute {
		t.Fatal("wrong backoff", delays)
	}

	// Failures at 0, 10, 30, 50, 70, ..., 190 minutes: alerts at 0, 70, 130 and 190 minutes.
	errorsLogged := logs.levels("ERROR")
	if len(errorsLogged) != 4 || !strings.Contains(errorsLogged[1], "failures=5") || !strings.Contains(errorsLogged[0], "reason=http_503") || !strings.Contains(errorsLogged[0], "failures=1") {
		t.Fatal("wrong alerts", errorsLogged)
	}

	for _, record := range logs.records {
		if strings.Contains(record, "example.com") {
			t.Fatal("log contains the error text", record)
		}
	}

	if recovered := logs.levels("INFO"); !slices.ContainsFunc(recovered, func(record string) bool {
		return strings.Contains(record, "web source recovered") && strings.Contains(record, "failures=11")
	}) {
		t.Fatal("recovery not logged", recovered)
	}
}

func TestPollerFailureKinds(t *testing.T) {
	for _, tc := range []struct {
		name     string
		fetcher  *fetcherFake
		store    *storeFake
		pipeline *pipelineFake
		reason   string
	}{
		{"timeout", &fetcherFake{results: []fetchResult{{err: context.DeadlineExceeded}}}, &storeFake{}, &pipelineFake{}, "reason=timeout"},
		{"unknown", &fetcherFake{results: []fetchResult{{err: errors.New("secret detail")}}}, &storeFake{}, &pipelineFake{}, "reason=internal"},
		{"missing key", &fetcherFake{results: []fetchResult{{offers: []domain.WebOffer{offer("", "{}")}}}}, &storeFake{keys: map[string]bool{}}, &pipelineFake{}, "reason=missing_key"},
		{"store", &fetcherFake{results: []fetchResult{{}}}, &storeFake{err: errors.New("database down")}, &pipelineFake{}, "reason=store"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			logs := recordLogs(t)
			delays := testPoller(t, tc.fetcher, tc.store, tc.pipeline, 2)

			if len(delays) != 2 || delays[0] != 10*time.Minute {
				t.Fatal("failure stopped the poller or did not back off", delays)
			}

			if errorsLogged := logs.levels("ERROR"); len(errorsLogged) != 1 || !strings.Contains(errorsLogged[0], tc.reason) || strings.Contains(errorsLogged[0], "secret") {
				t.Fatal("wrong alert", errorsLogged)
			}
		})
	}
}

type panicFetcher struct{}

func (panicFetcher) Fetch(context.Context) ([]domain.WebOffer, error) {
	panic("broken source")
}

func TestPollerSurvivesPanic(t *testing.T) {
	logs := recordLogs(t)
	poller := NewPoller("broken", panicFetcher{}, &storeFake{}, &pipelineFake{})
	ctx, cancel := context.WithCancel(t.Context())
	poller.wait = func(context.Context, time.Duration) error {
		cancel()
		return context.Canceled
	}

	if err := poller.Run(ctx); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}

	if errorsLogged := logs.levels("ERROR"); len(errorsLogged) != 1 || !strings.Contains(errorsLogged[0], "reason=panic") {
		t.Fatal("panic not reported", errorsLogged)
	}
}

type blockingFetcher struct {
	started chan struct{}
}

func (f blockingFetcher) Fetch(ctx context.Context) ([]domain.WebOffer, error) {
	close(f.started)
	<-ctx.Done()
	return nil, ctx.Err()
}

func TestPollerStopsDuringFetch(t *testing.T) {
	logs := recordLogs(t)
	fetcher := blockingFetcher{started: make(chan struct{})}
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() {
		done <- NewPoller("slow", fetcher, &storeFake{}, &pipelineFake{}).Run(ctx)
	}()

	<-fetcher.started
	cancel()

	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		t.Fatal("poller did not stop")
	}

	if errorsLogged := logs.levels("ERROR"); len(errorsLogged) != 0 {
		t.Fatal("shutdown was reported as a failure", errorsLogged)
	}
}

func TestDefaultJitterAndWait(t *testing.T) {
	poller := NewPoller("x", nil, nil, nil)
	for range 100 {
		if delay := poller.jitter(); delay < -jitter || delay > jitter {
			t.Fatal("jitter out of range", delay)
		}
	}

	if err := wait(t.Context(), time.Millisecond); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := wait(ctx, time.Hour); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

func TestSourceErrorText(t *testing.T) {
	err := domain.NewSourceError("short_page", nil)
	var sourceErr *domain.SourceError
	if !errors.As(err, &sourceErr) || sourceErr.Reason != "short_page" || err.Error() != "short_page: short_page" {
		t.Fatal("wrong source error", err)
	}
}

func TestPollerRetriesPipelineWhileOffersAreFresh(t *testing.T) {
	logs := recordLogs(t)
	pipeline := &pipelineFake{failures: 2}

	delays := testPoller(t, &fetcherFake{results: []fetchResult{{}}}, &storeFake{keys: map[string]bool{}}, pipeline, 3)

	if !slices.Equal(delays, []time.Duration{time.Minute, time.Minute, 5 * time.Minute}) || len(pipeline.calls) != 3 {
		t.Fatal("pipeline was not retried within the freshness window", delays, pipeline.calls)
	}

	if errorsLogged := logs.levels("ERROR"); len(errorsLogged) != 0 {
		t.Fatal("a recovered pipeline was reported", errorsLogged)
	}
}

func TestPollerReportsPipelineThatStaysBroken(t *testing.T) {
	logs := recordLogs(t)
	pipeline := &pipelineFake{err: errors.New("parse")}

	delays := testPoller(t, &fetcherFake{results: []fetchResult{{}}}, &storeFake{keys: map[string]bool{}}, pipeline, 5)

	// Runs at 0, 1, 2, 3 and 4 minutes after saving; the offers are fresh for five.
	want := []time.Duration{time.Minute, time.Minute, time.Minute, time.Minute, 10 * time.Minute}
	if !slices.Equal(delays, want) || len(pipeline.calls) != 5 {
		t.Fatal("wrong pipeline retries", delays, len(pipeline.calls))
	}

	if errorsLogged := logs.levels("ERROR"); len(errorsLogged) != 1 || !strings.Contains(errorsLogged[0], "reason=pipeline") {
		t.Fatal("broken pipeline not reported", errorsLogged)
	}
}

func TestPollerAlertsWhenSourceStaysEmpty(t *testing.T) {
	logs := recordLogs(t)
	fetcher := &fetcherFake{results: []fetchResult{{offers: []domain.WebOffer{offer("a", "{}")}}}}
	for range 600 {
		fetcher.results = append(fetcher.results, fetchResult{})
	}

	// 600 empty checks take 50 hours.
	testPoller(t, fetcher, &storeFake{keys: map[string]bool{}}, &pipelineFake{}, 601)

	alerts := logs.levels("ERROR")
	if len(alerts) != 2 || !strings.Contains(alerts[0], "web source lists no offers") {
		t.Fatal("wrong alerts for an empty source", alerts)
	}
}
