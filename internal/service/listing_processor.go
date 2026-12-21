package service

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"strings"
	"time"

	"github.com/google/uuid"

	"apartbot/internal/domain"
)

type ListingParser interface {
	Version() string
	Parse(domain.SourceMessage) (domain.Listing, error)
}

type ListingStore interface {
	ReadPending(context.Context, int64, string, string, string, time.Time) ([]domain.SourceMessage, error)
	SaveResult(context.Context, domain.ListingParseResult) error
}

type ListingProcessor struct {
	store   ListingStore
	parsers map[string]ListingParser
	random  io.Reader
	now     func() time.Time
	health  listingHealth
}

func NewListingProcessor(store ListingStore, parsers map[string]ListingParser, random io.Reader) *ListingProcessor {
	registered := make(map[string]ListingParser, len(parsers))
	for name, parser := range parsers {
		registered[normalizeSource(name)] = parser
	}
	return &ListingProcessor{store: store, parsers: registered, random: random, now: time.Now}
}

func normalizeSource(name string) string {
	return strings.ToLower(strings.TrimPrefix(strings.TrimSpace(name), "@"))
}

// Process parses all fresh messages of the source. A message that cannot be
// saved does not stop the others.
func (p *ListingProcessor) Process(ctx context.Context, name string, accountID int64, source string) error {
	name = normalizeSource(name)
	parser := p.parsers[name]
	if parser == nil {
		return nil
	}
	if accountID != domain.WebOfferAccountID {
		defer func() { p.health.checkSilence(name, p.now()) }()
	}
	for ctx.Err() == nil {
		messages, err := p.store.ReadPending(ctx, accountID, source, name, parser.Version(), p.now().Add(-domain.SourceMessageMaxAge))
		if err != nil {
			return err
		}
		if len(messages) == 0 {
			return nil
		}
		var saveErrs []error
		for _, message := range messages {
			if err := ctx.Err(); err != nil {
				return err
			}
			if !message.IsFresh(p.now()) {
				continue
			}
			result, err := prepareListingResult(message, name, parser, p.random)
			if err != nil {
				return err
			}
			if err := p.store.SaveResult(ctx, result); err != nil {
				saveErrs = append(saveErrs, err)
				continue
			}
			p.health.record(name, result.Status, p.now())
			if result.Status == "review" {
				slog.Warn("source message needs review", "message_id", message.ID, "source", name, "reason", result.ReasonCode)
			}
		}
		// The failed messages stay pending, so stop here and try them later.
		if len(saveErrs) > 0 {
			return errors.Join(saveErrs...)
		}
	}
	return ctx.Err()
}

func prepareListingResult(message domain.SourceMessage, name string, parser ListingParser, random io.Reader) (domain.ListingParseResult, error) {
	listing, parseErr := parseListing(message, name, parser)
	if parseErr == nil {
		parseErr = listing.Validate()
	}
	resultID, err := uuid.NewRandomFromReader(random)
	if err != nil {
		return domain.ListingParseResult{}, fmt.Errorf("generate listing parse result ID: %w", err)
	}
	result := domain.ListingParseResult{ID: resultID, SourceMessageID: message.ID, Parser: name, Version: parser.Version(), Status: "parsed"}
	if errors.Is(parseErr, domain.ErrNotListing) {
		if errors.Is(parseErr, domain.ErrSourceDeactivated) {
			slog.Error("source subscription was deactivated", "source", name)
		}
		result.Status, result.ReasonCode, result.Reason = "ignored", "not_listing", "known source bot service message"
	} else if parseErr != nil {
		result.Status, result.ReasonCode, result.Reason = "review", "invalid_listing", "parser returned an invalid listing"
		var failure *domain.ListingParseError
		if errors.As(parseErr, &failure) {
			result.ReasonCode, result.Reason = failure.Code, failure.Reason
		}
	} else {
		listing.ID, err = uuid.NewRandomFromReader(random)
		if err != nil {
			return domain.ListingParseResult{}, fmt.Errorf("generate listing ID: %w", err)
		}
		listing.SourceMessageID = message.ID
		result.Listing = &listing
	}
	return result, nil
}

// parseListing turns a parser panic into a review result, so one strange
// message cannot stop the bot.
func parseListing(message domain.SourceMessage, name string, parser ListingParser) (listing domain.Listing, err error) {
	defer func() {
		if recover() != nil {
			slog.Error("source parser panicked", "source", name)
			err = &domain.ListingParseError{Code: "parser_panic", Reason: "parser panicked"}
		}
	}()

	return parser.Parse(message)
}
