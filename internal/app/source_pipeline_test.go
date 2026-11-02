package app

import (
	"bytes"
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	"apartbot/internal/adapters/berlinflats"
	"apartbot/internal/domain"
	"apartbot/internal/service"
)

type pipelineListingStore struct {
	err   error
	steps *[]string
}

func (s pipelineListingStore) ReadPending(context.Context, int64, string, string, string, time.Time) ([]domain.SourceMessage, error) {
	*s.steps = append(*s.steps, "parse")
	return nil, s.err
}

func (s pipelineListingStore) SaveResult(context.Context, domain.ListingParseResult) error {
	return nil
}

type pipelineMatchingStore struct {
	err   error
	steps *[]string
}

func (s pipelineMatchingStore) MatchBatch(context.Context, int64, string, time.Time,
	func([]domain.MatchingListing, []domain.Subscription) ([]domain.Notification, error)) (bool, error) {
	*s.steps = append(*s.steps, "match")
	return false, s.err
}

func TestSourcePipelineMatchesAfterParsingFailure(t *testing.T) {
	for _, fail := range []bool{false, true} {
		var steps []string
		var parseErr, matchErr error
		if fail {
			parseErr, matchErr = errors.New("parse storage failed"), errors.New("matching storage failed")
		}
		random := bytes.NewReader(nil)
		pipeline := sourcePipeline{
			service.NewListingProcessor(pipelineListingStore{parseErr, &steps}, map[string]service.ListingParser{"berlinflatsbot": berlinflats.Parser{}}, random),
			service.NewMatchingProcessor(pipelineMatchingStore{matchErr, &steps}, random),
			nil,
		}
		err := pipeline.Process(t.Context(), "BerlinFlatsBot", 7, "user:42")
		if !reflect.DeepEqual(steps, []string{"parse", "match"}) || fail && (!errors.Is(err, parseErr) || !errors.Is(err, matchErr)) || !fail && err != nil {
			t.Fatal("pipeline order or failures lost", steps, err)
		}
	}
}
