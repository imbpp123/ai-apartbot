// Package websource polls web sources and feeds their new offers into the
// listing pipeline. Sources implement Fetcher in their own packages.
package websource

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math/rand/v2"
	"time"

	"github.com/google/uuid"

	"apartbot/internal/domain"
)

const (
	interval      = 5 * time.Minute
	jitter        = 30 * time.Second
	maxBackoff    = 4 * interval
	alertInterval = time.Hour
	pipelineRetry = time.Minute
	emptyLimit    = 24 * time.Hour
)

type Fetcher interface {
	Fetch(context.Context) ([]domain.WebOffer, error)
}

type Store interface {
	KnownKeys(ctx context.Context, accountID int64, source string, keys []string) (map[string]bool, error)
	SaveOffers(ctx context.Context, accountID int64, source string, messages []domain.SourceMessage, seenKeys []string, now time.Time) (int, error)
	PruneKeys(ctx context.Context, accountID int64, source string, now time.Time) error
	PruneExpired(ctx context.Context, accountID int64, source string, now time.Time) error
}

type Pipeline interface {
	Process(ctx context.Context, parser string, accountID int64, source string) error
}

// Poller checks one source every five minutes. A failing source waits longer
// before the next check and never stops the bot.
type Poller struct {
	source    string
	fetcher   Fetcher
	store     Store
	pipeline  Pipeline
	now       func() time.Time
	jitter    func() time.Duration
	wait      func(context.Context, time.Duration) error
	failures  int
	lastAlert time.Time
	// lastOffers is when the source last listed an offer or was reported as empty.
	lastOffers time.Time
}

func NewPoller(source string, fetcher Fetcher, store Store, pipeline Pipeline) *Poller {
	return &Poller{source: source, fetcher: fetcher, store: store, pipeline: pipeline, now: time.Now,
		jitter: func() time.Duration { return time.Duration(rand.Int64N(int64(2*jitter+1))) - jitter }, wait: wait}
}

// Run checks the source until the context ends.
func (p *Poller) Run(ctx context.Context) error {
	slog.Info("web source poller started", "component", "websource", "source", p.source)
	for {
		err := p.check(ctx)
		if ctx.Err() != nil {
			return ctx.Err()
		}

		if err != nil {
			p.recordFailure(err)
		} else {
			p.recordSuccess()
		}

		if err := p.wait(ctx, p.delay()); err != nil {
			return err
		}
	}
}

func (p *Poller) delay() time.Duration {
	delay := interval
	for i := 0; i < p.failures && delay < maxBackoff; i++ {
		delay *= 2
	}

	return min(delay, maxBackoff) + p.jitter()
}

func (p *Poller) check(ctx context.Context) (err error) {
	defer func() {
		if recovered := recover(); recovered != nil {
			err = domain.NewSourceError("panic", fmt.Errorf("%v", recovered))
		}
	}()

	offers, err := p.fetcher.Fetch(ctx)
	if err != nil {
		return err
	}

	now := p.now()
	if err := p.store.PruneExpired(ctx, domain.WebOfferAccountID, p.source, now); err != nil {
		return domain.NewSourceError("store", err)
	}

	if err := p.store.PruneKeys(ctx, domain.WebOfferAccountID, p.source, now); err != nil {
		return domain.NewSourceError("store", err)
	}

	keys, withPayload, err := uniqueOffers(offers)
	if err != nil {
		return err
	}

	known, err := p.store.KnownKeys(ctx, domain.WebOfferAccountID, p.source, keys)
	if err != nil {
		return domain.NewSourceError("store", err)
	}

	var messages []domain.SourceMessage
	for _, offer := range withPayload {
		if known[offer.Key] {
			continue
		}

		messages = append(messages, domain.SourceMessage{ID: uuid.New(), AccountID: domain.WebOfferAccountID, Source: p.source,
			SentAt: now, Payload: offer.Payload, ExternalKey: offer.Key})
	}

	saved, err := p.store.SaveOffers(ctx, domain.WebOfferAccountID, p.source, messages, keys, now)
	if err != nil {
		return domain.NewSourceError("store", err)
	}

	p.checkEmpty(len(keys), now)
	slog.Info("web source checked", "component", "websource", "source", p.source, "offers", len(keys), "saved", saved)

	return p.process(ctx, now)
}

// checkEmpty alerts when the source answers but has listed nothing for a day.
func (p *Poller) checkEmpty(offers int, now time.Time) {
	if offers > 0 || p.lastOffers.IsZero() {
		p.lastOffers = now
		return
	}

	if now.Sub(p.lastOffers) >= emptyLimit {
		p.lastOffers = now
		slog.Error("web source lists no offers", "component", "websource", "source", p.source)
	}
}

// process runs the pipeline. Saved offers are sent only while they are fresh,
// so a failed run is retried every minute within that window instead of
// waiting for the next check.
func (p *Poller) process(ctx context.Context, savedAt time.Time) error {
	for {
		err := p.pipeline.Process(ctx, p.source, domain.WebOfferAccountID, p.source)
		if err == nil || ctx.Err() != nil {
			return err
		}

		if p.now().Add(pipelineRetry).Sub(savedAt) >= domain.SourceMessageMaxAge {
			return domain.NewSourceError("pipeline", err)
		}

		slog.Warn("web source pipeline failed; will retry", "component", "websource", "source", p.source, "reason", "pipeline")
		if err := p.wait(ctx, pipelineRetry); err != nil {
			return err
		}
	}
}

// uniqueOffers returns all keys and the offers with a payload, each key once.
func uniqueOffers(offers []domain.WebOffer) ([]string, []domain.WebOffer, error) {
	seen := map[string]bool{}
	var keys []string
	var withPayload []domain.WebOffer
	for _, offer := range offers {
		if offer.Key == "" {
			return nil, nil, domain.NewSourceError("missing_key", nil)
		}

		if seen[offer.Key] {
			continue
		}

		seen[offer.Key] = true
		keys = append(keys, offer.Key)
		if len(offer.Payload) > 0 {
			withPayload = append(withPayload, offer)
		}
	}

	return keys, withPayload, nil
}

func (p *Poller) recordFailure(err error) {
	p.failures++
	reason := failureReason(err)
	now := p.now()
	if p.failures == 1 || now.Sub(p.lastAlert) >= alertInterval {
		p.lastAlert = now
		slog.Error("web source check failed", "component", "websource", "source", p.source, "reason", reason, "failures", p.failures)
		return
	}

	slog.Warn("web source check failed; will retry", "component", "websource", "source", p.source, "reason", reason, "failures", p.failures)
}

func (p *Poller) recordSuccess() {
	if p.failures == 0 {
		return
	}

	slog.Info("web source recovered", "component", "websource", "source", p.source, "failures", p.failures)
	p.failures = 0
	p.lastAlert = time.Time{}
}

func failureReason(err error) string {
	var sourceErr *domain.SourceError
	if errors.As(err, &sourceErr) {
		return sourceErr.Reason
	}

	if errors.Is(err, context.DeadlineExceeded) {
		return "timeout"
	}

	return "internal"
}

func wait(ctx context.Context, delay time.Duration) error {
	timer := time.NewTimer(delay)
	defer timer.Stop()

	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}
