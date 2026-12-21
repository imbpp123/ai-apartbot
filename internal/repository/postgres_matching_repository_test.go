package repository

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"apartbot/internal/domain"
)

type matchingTransactionStub struct {
	pgx.Tx
	queries    []*rowsStub
	queryErrAt int
	execErrAt  int
	queryCalls int
	execCalls  int
	commitErr  error
	failure    error
	committed  bool
	rolledBack bool
}

func (s *matchingTransactionStub) Query(context.Context, string, ...any) (pgx.Rows, error) {
	s.queryCalls++
	if s.queryErrAt == s.queryCalls {
		return nil, s.failure
	}
	return s.queries[s.queryCalls-1], nil
}

func (s *matchingTransactionStub) Exec(context.Context, string, ...any) (pgconn.CommandTag, error) {
	s.execCalls++
	if s.execErrAt == s.execCalls {
		return pgconn.CommandTag{}, s.failure
	}
	return pgconn.NewCommandTag("UPDATE 1"), nil
}

func (s *matchingTransactionStub) Commit(context.Context) error {
	s.committed = s.commitErr == nil
	return s.commitErr
}

func (s *matchingTransactionStub) Rollback(context.Context) error {
	s.rolledBack = true
	return nil
}

type matchingDatabaseStub struct {
	tx      *matchingTransactionStub
	err     error
	options pgx.TxOptions
}

func (s *matchingDatabaseStub) BeginTx(_ context.Context, options pgx.TxOptions) (pgx.Tx, error) {
	s.options = options
	return s.tx, s.err
}

func matchingDatabaseFixture() *matchingDatabaseStub {
	now := time.Now().UTC()
	return &matchingDatabaseStub{tx: &matchingTransactionStub{failure: errors.New("database failed"), queries: []*rowsStub{
		{data: []rowStub{{values: []any{uuid.New(), uuid.New(), "long", 2.5, 1200, "Friedenau, Berlin", "https://example.com/1", "1", (*float64)(nil), false, false, []string{"Friedenau"}, "berlinflatsbot", now, now}}}},
		{data: []rowStub{{values: []any{uuid.New(), testUserID, "42", (*string)(nil), (*int)(nil), (*int)(nil), (*int)(nil), (*int)(nil), []string(nil), (*int)(nil), (*int)(nil), "en"}}}},
		{},
	}}}
}

func prepareMatchingFixture(listings []domain.MatchingListing, subscriptions []domain.Subscription) ([]domain.Notification, error) {
	return []domain.Notification{{ID: uuid.New(), UserID: subscriptions[0].UserID, ListingID: listings[0].Listing.ID,
		TelegramID: subscriptions[0].TelegramID, URL: listings[0].Listing.URL, FilterSnapshot: subscriptions[0].Filter,
		Text: "Prepared", CreatedAt: listings[0].SentAt, ExpiresAt: listings[0].SentAt.Add(domain.SourceMessageMaxAge), Status: "pending"}}, nil
}

func TestMatchingTransactionErrors(t *testing.T) {
	for _, stage := range []string{"begin", "listing query", "listing scan", "listing iteration", "subscription query", "subscription scan", "subscription iteration", "prepare", "notification insert", "marker update", "commit"} {
		t.Run(stage, func(t *testing.T) {
			db := matchingDatabaseFixture()
			tx, failure := db.tx, db.tx.failure
			prepare := prepareMatchingFixture
			switch stage {
			case "begin":
				db.err = failure
			case "listing query":
				tx.queryErrAt = 1
			case "listing scan":
				tx.queries[0].data[0].err = failure
			case "listing iteration":
				tx.queries[0].err = failure
			case "subscription query":
				tx.queryErrAt = 2
			case "subscription scan":
				tx.queries[1].data[0].err = failure
			case "subscription iteration":
				tx.queries[1].err = failure
			case "prepare":
				prepare = func([]domain.MatchingListing, []domain.Subscription) ([]domain.Notification, error) {
					return nil, failure
				}
			case "notification insert":
				tx.execErrAt = 1
			case "marker update":
				tx.execErrAt = 2
			case "commit":
				tx.commitErr = failure
			}
			more, err := NewPostgresMatchingRepository(db).MatchBatch(t.Context(), 7, "user:42", time.Now(), prepare)
			if more || !errors.Is(err, failure) || tx.committed || stage != "begin" && !tx.rolledBack {
				t.Fatal("matching error or rollback lost", more, err, tx)
			}
		})
	}
}

func TestMatchingTransactionCompletion(t *testing.T) {
	for _, empty := range []bool{false, true} {
		db := matchingDatabaseFixture()
		if empty {
			db.tx.queries[0].data = nil
		}
		more, err := NewPostgresMatchingRepository(db).MatchBatch(t.Context(), 7, "source", time.Now(), prepareMatchingFixture)
		if err != nil || more == empty || db.tx.committed == empty || !db.tx.rolledBack || db.options.IsoLevel != pgx.RepeatableRead {
			t.Fatal("batch completion or isolation changed", more, err)
		}
		for i := 0; i < db.tx.queryCalls; i++ {
			if !db.tx.queries[i].closed {
				t.Fatal("matching rows were not closed")
			}
		}
	}
}

func TestNotificationRejectsInvalidData(t *testing.T) {
	for _, field := range []string{"ID", "user", "listing", "filter ID", "status", "text", "URL", "recipient", "created", "expiry", "filter"} {
		t.Run(field, func(t *testing.T) {
			db := matchingDatabaseFixture()
			notifications, _ := prepareMatchingFixture([]domain.MatchingListing{{Listing: domain.Listing{ID: uuid.New(), URL: "https://example.com"}, SentAt: time.Now()}},
				[]domain.Subscription{{UserID: testUserID, TelegramID: "42", Filter: domain.ApartmentFilter{ID: uuid.New()}}})
			n := notifications[0]
			switch field {
			case "ID":
				n.ID = uuid.Nil
			case "user":
				n.UserID = uuid.Nil
			case "listing":
				n.ListingID = uuid.Nil
			case "filter ID":
				n.FilterSnapshot.ID = uuid.Nil
			case "status":
				n.Status = "sent"
			case "text":
				n.Text = " "
			case "URL":
				n.URL = ""
			case "recipient":
				n.TelegramID = ""
			case "created":
				n.CreatedAt = time.Time{}
			case "expiry":
				n.ExpiresAt = n.CreatedAt.Add(-time.Second)
			case "filter":
				n.FilterSnapshot.Rooms = &domain.RoomFilter{Min: intPtr(2), Max: intPtr(2)}
			}
			if err := saveNotification(t.Context(), db.tx, n); err == nil || db.tx.execCalls != 0 {
				t.Fatal("invalid notification reached storage", err)
			}
		})
	}
}
