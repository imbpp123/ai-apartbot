package repository

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/google/uuid"

	"apartbot/internal/domain"
)

func validListingResult() domain.ListingParseResult {
	return domain.ListingParseResult{ID: uuid.MustParse("00000000-0000-4000-8000-000000000002"), SourceMessageID: testUserID, Parser: "berlinflatsbot", Version: "1", Status: "parsed",
		Listing: &domain.Listing{ID: uuid.MustParse("00000000-0000-4000-8000-000000000003"), RentalPeriod: "long", Rooms: 3.5, PriceEUR: 1200, Address: "Berlin", URL: "https://example.com", ExternalID: "123"}}
}

func TestListingPendingQueries(t *testing.T) {
	sent := time.Unix(1700000000, 0).UTC()
	rows := &rowsStub{data: []rowStub{{values: []any{testUserID, int64(7), "user:42", 18, sent, "Apartment", []byte(`{}`)}}}}
	db := &databaseStub{rows: rows}
	got, err := NewPostgresListingRepository(db).ReadPending(t.Context(), 7, "user:42", "berlinflatsbot", "1", sent.Add(-domain.SourceMessageMaxAge))
	if err != nil || len(got) != 1 || got[0].ID != testUserID || got[0].MessageID != 18 || string(got[0].Payload) != "{}" || !rows.closed {
		t.Fatal("pending message changed or rows stayed open", got, err)
	}
	if db.calls[0].ctx != t.Context() || !reflect.DeepEqual(db.calls[0].args, []any{int64(7), "user:42", "berlinflatsbot", "1", sent.Add(-domain.SourceMessageMaxAge)}) {
		t.Fatal("wrong pending query scope", db.calls)
	}
}

func TestListingPendingErrors(t *testing.T) {
	want := errors.New("query failed")
	for _, tc := range []struct {
		err  error
		rows *rowsStub
	}{
		{want, nil},
		{nil, &rowsStub{data: []rowStub{{err: want}}}},
		{nil, &rowsStub{err: want}},
	} {
		db := &databaseStub{err: tc.err, rows: tc.rows}
		if _, err := NewPostgresListingRepository(db).ReadPending(t.Context(), 7, "user:42", "bot", "1", time.Unix(1700000000, 0)); !errors.Is(err, want) || tc.rows != nil && !tc.rows.closed {
			t.Fatal("read failure or cleanup was lost", err)
		}
	}
}

func TestListingResultWrites(t *testing.T) {
	db := &databaseStub{}
	repo := NewPostgresListingRepository(db)
	result := validListingResult()
	result.Listing.ExchangeRequired = true
	if err := repo.SaveResult(t.Context(), result); err != nil || len(db.calls) != 1 || db.calls[0].ctx != t.Context() || db.calls[0].args[1] != testUserID.String() || db.calls[0].args[4] != 3.5 || db.calls[0].args[0] != result.Listing.ID.String() || db.calls[0].args[11] != result.ID.String() || db.calls[0].args[16] != true {
		t.Fatal("result was not saved with its source", err, db.calls)
	}
	want := errors.New("save failed")
	db.err = want
	if err := repo.SaveResult(context.Background(), result); !errors.Is(err, want) {
		t.Fatal("save error was lost", err)
	}
	result.Listing = nil
	if err := repo.SaveResult(t.Context(), result); err == nil || len(db.calls) != 2 {
		t.Fatal("missing listing was accepted", err)
	}
	result.Listing = &domain.Listing{}
	if err := repo.SaveResult(t.Context(), result); err == nil || len(db.calls) != 2 {
		t.Fatal("invalid listing was accepted", err)
	}
}

func TestListingResultRequiresApplicationIDs(t *testing.T) {
	for _, missing := range []string{"result", "listing"} {
		db := &databaseStub{}
		result := validListingResult()
		if missing == "result" {
			result.ID = uuid.Nil
		} else {
			result.Listing.ID = uuid.Nil
		}
		if err := NewPostgresListingRepository(db).SaveResult(t.Context(), result); err == nil || len(db.calls) != 0 {
			t.Fatal("entity without an ID reached the database", missing, err)
		}
	}
}
