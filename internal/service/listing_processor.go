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

func (p *ListingProcessor) Process(ctx context.Context, name string, accountID int64, source string) error {
	name = normalizeSource(name)
	parser := p.parsers[name]
	if parser == nil {
		return nil
	}
	for ctx.Err() == nil {
		messages, err := p.store.ReadPending(ctx, accountID, source, name, parser.Version(), p.now().Add(-domain.SourceMessageMaxAge))
		if err != nil {
			return err
		}
		if len(messages) == 0 {
			return nil
		}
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
				return err
			}
			if result.Status == "review" {
				slog.Warn("source message needs review", "message_id", message.ID, "parser", name, "reason", result.ReasonCode)
			}
		}
	}
	return ctx.Err()
}

func prepareListingResult(message domain.SourceMessage, name string, parser ListingParser, random io.Reader) (domain.ListingParseResult, error) {
	listing, parseErr := parser.Parse(message)
	if parseErr == nil {
		parseErr = listing.Validate()
	}
	resultID, err := uuid.NewRandomFromReader(random)
	if err != nil {
		return domain.ListingParseResult{}, fmt.Errorf("generate listing parse result ID: %w", err)
	}
	result := domain.ListingParseResult{ID: resultID, SourceMessageID: message.ID, Parser: name, Version: parser.Version(), Status: "parsed"}
	if errors.Is(parseErr, domain.ErrNotListing) {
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
