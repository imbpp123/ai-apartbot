package repository

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"apartbot/internal/domain"
)

func TestPostgresSourceQueries(t *testing.T) {
	db := &databaseStub{row: rowStub{values: []any{testUserID, 17}}}
	repo := NewPostgresSourceRepository(db)
	if id, err := repo.ReadCursor(t.Context(), 7, "user:42"); err != nil || id.MessageID != 17 || id.ID != testUserID {
		t.Fatal("wrong source cursor", id, err)
	}
	if err := repo.SaveCursor(t.Context(), domain.SourceCursor{ID: testUserID, AccountID: 7, Source: "user:42", MessageID: 18}); err != nil {
		t.Fatal(err)
	}
	message := domain.SourceMessage{ID: testUserID, AccountID: 7, Source: "user:42", MessageID: 18, SentAt: time.Unix(1700000000, 0).UTC(),
		Text: "Hello'; DROP TABLE source_messages; --", Payload: []byte(`{"Message":"Hello"}`)}
	if err := repo.SaveMessage(t.Context(), message); err != nil {
		t.Fatal(err)
	}
	for i, want := range [][]any{
		{int64(7), "user:42"}, {int64(7), "user:42", 18, testUserID.String()},
		{int64(7), "user:42", 18, message.SentAt, message.Text, string(message.Payload), testUserID.String()},
	} {
		call := db.calls[i]
		if call.ctx != t.Context() || !reflect.DeepEqual(call.args, want) || strings.Contains(call.query, message.Text) {
			t.Fatal("wrong query context or parameters", call)
		}
	}
}

func TestPostgresSourceErrors(t *testing.T) {
	for _, failure := range []error{pgx.ErrNoRows, fmt.Errorf("scan: %w", pgx.ErrNoRows), context.Canceled, errors.New("database failed")} {
		db := &databaseStub{row: rowStub{err: failure}, err: failure}
		repo := NewPostgresSourceRepository(db)
		id, err := repo.ReadCursor(t.Context(), 7, "user:42")
		if errors.Is(failure, pgx.ErrNoRows) {
			if id.MessageID != 0 || err != nil {
				t.Fatal("missing cursor was not empty", id, err)
			}
		} else if !errors.Is(err, failure) {
			t.Fatal("cursor read error was lost", err)
		}
		if err := repo.SaveCursor(t.Context(), domain.SourceCursor{AccountID: 7, Source: "user:42", MessageID: 18}); !errors.Is(err, failure) {
			t.Fatal("cursor write error was lost", err)
		}
		if err := repo.SaveMessage(t.Context(), domain.SourceMessage{}); !errors.Is(err, failure) {
			t.Fatal("message write error was lost", err)
		}
	}
}

func TestPostgresSourcePersistence(t *testing.T) {
	db := newPostgresTestDatabase(t)
	repo := NewPostgresSourceRepository(db.pool)
	if id, err := repo.ReadCursor(t.Context(), 7, "user:42"); err != nil || id.MessageID != 0 {
		t.Fatal("new cursor was not empty", id, err)
	}
	for _, owner := range []struct {
		account int64
		source  string
	}{{7, "user:42"}, {8, "user:42"}, {7, "channel:42"}} {
		message := domain.SourceMessage{AccountID: owner.account, Source: owner.source, MessageID: 18,
			SentAt: time.Unix(1700000000, 0).UTC(), Text: "Apartment", Payload: []byte(`{"url":"https://example.com"}`)}
		for range 2 {
			if err := repo.SaveMessage(t.Context(), message); err != nil {
				t.Fatal(err)
			}
		}
		if err := repo.SaveCursor(t.Context(), domain.SourceCursor{AccountID: owner.account, Source: owner.source, MessageID: 18}); err != nil {
			t.Fatal(err)
		}
	}
	if err := repo.SaveCursor(t.Context(), domain.SourceCursor{AccountID: 7, Source: "user:42", MessageID: 9}); err != nil {
		t.Fatal(err)
	}
	fresh := NewPostgresSourceRepository(db.pool)
	if id, err := fresh.ReadCursor(t.Context(), 7, "user:42"); err != nil || id.MessageID != 18 || id.ID == uuid.Nil {
		t.Fatal("cursor moved backwards or did not survive restart", id, err)
	}
	var count int
	if err := db.pool.QueryRow(t.Context(), "SELECT count(*) FROM source_messages").Scan(&count); err != nil || count != 3 {
		t.Fatal("messages were duplicated or sources were mixed", count, err)
	}
	var text, url string
	if err := db.pool.QueryRow(t.Context(), "SELECT text, payload->>'url' FROM source_messages WHERE account_id = 7 AND source = 'user:42' AND message_id = 18").Scan(&text, &url); err != nil || text != "Apartment" || url != "https://example.com" {
		t.Fatal("message payload was not saved", text, url, err)
	}
}

func TestPostgresSourceIDsSurviveDuplicates(t *testing.T) {
	db := newPostgresTestDatabase(t)
	repo := NewPostgresSourceRepository(db.pool)
	messageID := uuid.MustParse("00000000-0000-4000-8000-000000000001")
	cursorID := uuid.MustParse("00000000-0000-4000-8000-000000000002")
	message := domain.SourceMessage{ID: messageID, AccountID: 7, Source: "user:42", MessageID: 18,
		SentAt: time.Unix(1700000000, 0).UTC(), Text: "Apartment", Payload: []byte(`{}`)}
	cursor := domain.SourceCursor{ID: cursorID, AccountID: 7, Source: "user:42", MessageID: 18}
	if err := repo.SaveMessage(t.Context(), message); err != nil {
		t.Fatal(err)
	}
	if err := repo.SaveCursor(t.Context(), cursor); err != nil {
		t.Fatal(err)
	}
	message.ID = uuid.MustParse("00000000-0000-4000-8000-000000000003")
	cursor.ID = uuid.MustParse("00000000-0000-4000-8000-000000000004")
	cursor.MessageID = 19
	if err := repo.SaveMessage(t.Context(), message); err != nil {
		t.Fatal(err)
	}
	if err := repo.SaveCursor(t.Context(), cursor); err != nil {
		t.Fatal(err)
	}
	stored, err := repo.ReadCursor(t.Context(), 7, "user:42")
	if err != nil || stored.ID != cursorID || stored.MessageID != 19 {
		t.Fatal("cursor update changed its UUID", stored, err)
	}
	var got uuid.UUID
	if err := db.pool.QueryRow(t.Context(), "SELECT id FROM source_messages WHERE account_id = 7 AND source = 'user:42' AND message_id = 18").Scan(&got); err != nil || got != messageID {
		t.Fatal("duplicate message changed its UUID", got, err)
	}
}

func TestPostgresSourcePruneParametersAndErrors(t *testing.T) {
	now := time.Date(2026, time.November, 2, 12, 0, 0, 0, time.UTC)
	db := &databaseStub{}
	repo := NewPostgresSourceRepository(db)
	if err := repo.PruneExpired(t.Context(), 7, "user:42", now); err != nil || len(db.calls) != 1 || db.calls[0].ctx != t.Context() || !reflect.DeepEqual(db.calls[0].args, []any{int64(7), "user:42", now}) {
		t.Fatal("wrong retention query scope or time", db.calls, err)
	}
	want := errors.New("delete failed")
	db.err = want
	if err := repo.PruneExpired(t.Context(), 7, "user:42", now); !errors.Is(err, want) {
		t.Fatal("retention error was hidden", err)
	}
}
