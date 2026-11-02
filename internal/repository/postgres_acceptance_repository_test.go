package repository

import (
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"apartbot/internal/domain"
)

func acceptanceRepositoryFixture() (*PostgresAcceptanceRepository, *deliveryDatabaseStub) {
	now := time.Now().UTC()
	messageID := uuid.New()
	tx := &deliveryTransactionStub{data: []rowStub{
		{values: []any{testUserID, "7"}},
		{values: []any{uuid.New(), (*string)(nil), (*int)(nil), (*int)(nil), (*int)(nil), (*int)(nil), []string(nil), (*int)(nil), (*int)(nil), "en"}},
		{values: []any{uuid.New()}},
	}}
	tx.queries = []*rowsStub{{data: []rowStub{{values: []any{messageID, int64(7), "channel:42", 13, now, "Message", []byte(`{}`)}}}}}
	db := &deliveryDatabaseStub{tx: tx}
	return NewPostgresAcceptanceRepository(db), db
}

func prepareAcceptanceFixture(message domain.SourceMessage, user domain.User, filter *domain.ApartmentFilter) (domain.AcceptanceResult, error) {
	result := validListingResult()
	result.SourceMessageID = message.ID
	n := domain.Notification{ID: uuid.New(), Kind: "acceptance", SourceMessageID: message.ID, UserID: user.ID, TelegramID: user.TelegramID,
		ListingID: result.Listing.ID, Text: "Diagnostic", CreatedAt: time.Now(), ExpiresAt: time.Now().Add(time.Minute), Status: "pending", AcceptanceStatus: "matched"}
	if filter != nil {
		n.FilterSnapshot = filter.Clone()
	}
	return domain.AcceptanceResult{ParseResult: result, Notification: n}, nil
}

func TestAcceptanceRepositoryBatch(t *testing.T) {
	repo, db := acceptanceRepositoryFixture()
	more, err := repo.AcceptanceBatch(t.Context(), 7, "channel:42", time.Now().Add(-time.Minute), prepareAcceptanceFixture)
	if err != nil || !more || !db.tx.committed || !db.tx.rolledBack || !db.tx.queries[0].closed || db.tx.execCalls != 2 {
		t.Fatal("acceptance batch did not commit parse and report", more, err)
	}
}

func TestAcceptanceRepositoryErrors(t *testing.T) {
	for _, stage := range []string{"begin", "query", "scan", "iteration", "owner", "missing owner", "filter", "callback", "wrong owner", "parse save", "listing ID", "report save", "commit"} {
		t.Run(stage, func(t *testing.T) {
			repo, db := acceptanceRepositoryFixture()
			failure := errors.New("database failed")
			prepare := prepareAcceptanceFixture
			switch stage {
			case "begin":
				db.beginErr = failure
			case "query":
				db.tx.queryErrAt, db.tx.failure = 1, failure
			case "scan":
				db.tx.queries[0].data[0].err = failure
			case "iteration":
				db.tx.queries[0].err = failure
			case "owner":
				db.tx.data[0].err = failure
			case "missing owner":
				db.tx.data[0].err, failure = pgx.ErrNoRows, domain.ErrUserNotFound
			case "filter":
				db.tx.data[1].err = failure
			case "callback":
				prepare = func(domain.SourceMessage, domain.User, *domain.ApartmentFilter) (domain.AcceptanceResult, error) {
					return domain.AcceptanceResult{}, failure
				}
			case "wrong owner":
				prepare = func(message domain.SourceMessage, user domain.User, filter *domain.ApartmentFilter) (domain.AcceptanceResult, error) {
					result, err := prepareAcceptanceFixture(message, user, filter)
					result.Notification.UserID = uuid.New()
					return result, err
				}
			case "parse save":
				db.tx.execErrAt, db.tx.failure = 1, failure
			case "listing ID":
				db.tx.data[2].err = failure
			case "report save":
				db.tx.execErrAt, db.tx.failure = 2, failure
			case "commit":
				db.tx.commitErr = failure
			}
			more, err := repo.AcceptanceBatch(t.Context(), 7, "channel:42", time.Now(), prepare)
			if more || err == nil || stage != "wrong owner" && !errors.Is(err, failure) || db.tx.committed || stage != "begin" && !db.tx.rolledBack {
				t.Fatal("acceptance error or rollback was lost", more, err)
			}
		})
	}
}

func TestAcceptanceRepositoryEmptyAndExpiredMessages(t *testing.T) {
	repo, db := acceptanceRepositoryFixture()
	db.tx.queries[0].data = nil
	if more, err := repo.AcceptanceBatch(t.Context(), 7, "channel:42", time.Now(), prepareAcceptanceFixture); more || err != nil || db.tx.reads != 0 {
		t.Fatal("empty batch loaded an owner", more, err)
	}
	repo, db = acceptanceRepositoryFixture()
	if more, err := repo.AcceptanceBatch(t.Context(), 7, "channel:42", time.Now(), func(domain.SourceMessage, domain.User, *domain.ApartmentFilter) (domain.AcceptanceResult, error) {
		return domain.AcceptanceResult{}, domain.ErrNotificationExpired
	}); !more || err != nil || db.tx.execCalls != 0 {
		t.Fatal("expired message was stored", more, err)
	}
	if err := saveAcceptanceNotification(t.Context(), db.tx, domain.Notification{}); err == nil {
		t.Fatal("empty acceptance notification was accepted")
	}
}
