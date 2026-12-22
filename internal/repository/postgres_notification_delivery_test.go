package repository

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"apartbot/internal/domain"
)

type deliveryTransactionStub struct {
	matchingTransactionStub
	data  []rowStub
	reads int
}

func (s *deliveryTransactionStub) QueryRow(context.Context, string, ...any) pgx.Row {
	row := s.data[s.reads]
	s.reads++
	return row
}

type deliveryDatabaseStub struct {
	databaseStub
	tx       *deliveryTransactionStub
	beginErr error
}

func (s *deliveryDatabaseStub) BeginTx(context.Context, pgx.TxOptions) (pgx.Tx, error) {
	return s.tx, s.beginErr
}

func deliveryRepositoryFixture() (*PostgresNotificationDelivery, *deliveryDatabaseStub, domain.NotificationDelivery) {
	now := time.Now().UTC()
	claim := domain.NotificationDelivery{Notification: domain.Notification{ID: uuid.New(), UserID: testUserID, ListingID: uuid.New(),
		TelegramID: "42", URL: "https://example.com/1", CreatedAt: now, ExpiresAt: now.Add(time.Minute)}, ClaimToken: uuid.New(), LeaseUntil: now.Add(time.Minute)}
	db := &deliveryDatabaseStub{tx: &deliveryTransactionStub{data: []rowStub{
		{values: []any{claim.ID, claim.UserID, claim.ListingID, claim.TelegramID, claim.URL, "Old", now, now.Add(time.Minute), 0, "listing", uuid.Nil}},
		{values: []any{claim.ListingID, uuid.New(), "long", 2.5, 1200, "Friedenau, Berlin", claim.URL, "1", (*float64)(nil), false, false, []string{"Friedenau"}, "berlinflatsbot", now, int64(7), "parsed"}},
		{values: []any{"42", false, int64(7)}},
		{values: []any{uuid.New(), (*string)(nil), intPtr(2), intPtr(3), (*int)(nil), intPtr(1400), []string{"Friedenau"}, intPtr(50), (*int)(nil), "ru"}},
	}}}
	return NewPostgresNotificationDelivery(db), db, claim
}

func prepareRepositoryNotification(state domain.DeliveryState) (domain.Notification, error) {
	n := state.Delivery.Notification
	n.Text, n.FilterSnapshot = "New", state.Filter.Clone()
	return n, nil
}

func TestDeliveryRepositoryPreparation(t *testing.T) {
	repo, db, claim := deliveryRepositoryFixture()
	fresh, err := repo.Prepare(t.Context(), claim, time.Now(), time.Now().Add(time.Minute), prepareRepositoryNotification)
	if err != nil || fresh.Text != "New" || fresh.Attempts != 1 || fresh.RecipientEpoch != 7 || fresh.FilterSnapshot.Rooms == nil ||
		fresh.FilterSnapshot.Price == nil || fresh.FilterSnapshot.Space == nil || !db.tx.committed || !db.tx.rolledBack {
		t.Fatal("delivery preparation lost current state or transaction", fresh, err)
	}
}

func TestDeliveryRepositoryPreparationErrors(t *testing.T) {
	for _, stage := range []string{"begin", "claim", "claim missing", "listing", "listing missing", "user", "filter", "callback", "update", "commit"} {
		t.Run(stage, func(t *testing.T) {
			repo, db, claim := deliveryRepositoryFixture()
			failure := errors.New("database failed")
			prepare := prepareRepositoryNotification
			switch stage {
			case "begin":
				db.beginErr = failure
			case "claim":
				db.tx.data[0].err = failure
			case "claim missing":
				db.tx.data[0].err, failure = pgx.ErrNoRows, domain.ErrDeliveryLost
			case "listing":
				db.tx.data[1].err = failure
			case "listing missing":
				db.tx.data[1].err, failure = pgx.ErrNoRows, domain.ErrNotificationCancelled
			case "user":
				db.tx.data[2].err = failure
			case "filter":
				db.tx.data[3].err = failure
			case "callback":
				prepare = func(domain.DeliveryState) (domain.Notification, error) { return domain.Notification{}, failure }
			case "update":
				db.tx.execErrAt, db.tx.failure = 1, failure
			case "commit":
				db.tx.commitErr = failure
			}
			if _, err := repo.Prepare(t.Context(), claim, time.Now(), time.Now().Add(time.Minute), prepare); !errors.Is(err, failure) || db.tx.committed || stage != "begin" && !db.tx.rolledBack {
				t.Fatal("preparation error or rollback lost", err)
			}
		})
	}
	repo, db, claim := deliveryRepositoryFixture()
	db.tx.data[3].err = pgx.ErrNoRows
	_, err := repo.Prepare(t.Context(), claim, time.Now(), time.Now().Add(time.Minute), func(state domain.DeliveryState) (domain.Notification, error) {
		if state.Filter != nil {
			t.Fatal("missing active filter became an empty subscription")
		}
		return domain.Notification{}, domain.ErrNotificationCancelled
	})
	if !errors.Is(err, domain.ErrNotificationCancelled) {
		t.Fatal(err)
	}
}

func TestDeliveryRepositoryClaimAndFinishErrors(t *testing.T) {
	for _, failure := range []error{pgx.ErrNoRows, context.Canceled, errors.New("database failed")} {
		repo, db, claim := deliveryRepositoryFixture()
		db.row = rowStub{err: failure}
		want := failure
		if failure == pgx.ErrNoRows {
			want = domain.ErrNoNotification
		}
		if _, err := repo.Claim(t.Context(), uuid.New(), time.Now(), time.Now().Add(time.Minute)); !errors.Is(err, want) {
			t.Fatal("claim error lost", err)
		}
		if failure == pgx.ErrNoRows {
			want = domain.ErrDeliveryLost
		}
		if err := repo.Finish(t.Context(), claim, domain.DeliveryResult{Status: "failed"}); !errors.Is(err, want) {
			t.Fatal("finish error lost", err)
		}
	}
	repo, db, claim := deliveryRepositoryFixture()
	for _, result := range []domain.DeliveryResult{{Status: "wrong"}, {Status: "sent"}, {Status: "sent", MessageID: 7}, {Status: "pending"}} {
		if err := repo.Finish(t.Context(), claim, result); err == nil || len(db.calls) != 0 {
			t.Fatal("invalid result reached the database", err)
		}
	}
	if _, err := repo.Claim(t.Context(), uuid.Nil, time.Now(), time.Now().Add(time.Minute)); err == nil || len(db.calls) != 0 {
		t.Fatal("zero claim token reached the database", err)
	}
	db.row = rowStub{values: []any{claim.ID}}
	if err := repo.Finish(t.Context(), claim, domain.DeliveryResult{Status: "sent", MessageID: 7, SentAt: time.Now()}); err != nil || db.calls[0].args[1] != claim.ClaimToken {
		t.Fatal("completion did not use the claim token", err)
	}
}

func TestDeliveryRepositoryRecipientErrors(t *testing.T) {
	repo, db, _ := deliveryRepositoryFixture()
	db.row = rowStub{values: []any{true, int64(2)}}
	if got, err := repo.TelegramRecipient(t.Context(), "42"); err != nil || !got.Blocked || got.Epoch != 2 {
		t.Fatal("recipient state changed", got, err)
	}
	for _, failure := range []error{pgx.ErrNoRows, context.Canceled} {
		db.row = rowStub{err: failure}
		want := failure
		if failure == pgx.ErrNoRows {
			want = domain.ErrUserNotFound
		}
		if _, err := repo.TelegramRecipient(t.Context(), "42"); !errors.Is(err, want) {
			t.Fatal("recipient error lost", err)
		}
	}
	db.err = context.Canceled
	if err := repo.BlockTelegram(t.Context(), "42", 2); !errors.Is(err, context.Canceled) {
		t.Fatal("block error lost", err)
	}
}
