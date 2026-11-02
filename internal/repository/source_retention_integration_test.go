package repository

import (
	"testing"
	"time"

	"github.com/google/uuid"

	"apartbot/internal/domain"
)

func TestSourceRetentionAndFreshQueue(t *testing.T) {
	db := newPostgresTestDatabase(t)
	connection, err := db.pool.Acquire(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer connection.Release()
	if _, err := connection.Exec(t.Context(), "SET TIME ZONE 'UTC'"); err != nil {
		t.Fatal(err)
	}
	sources := NewPostgresSourceRepository(connection)
	listings := NewPostgresListingRepository(connection)
	now := time.Date(2026, time.November, 2, 12, 0, 0, 0, time.UTC)
	monthAgo := time.Date(2026, time.October, 2, 12, 0, 0, 0, time.UTC)
	var ids []uuid.UUID
	for i, item := range []struct {
		account int64
		source  string
		sentAt  time.Time
	}{
		{7, "user:42", monthAgo.Add(-time.Microsecond)},
		{7, "user:42", monthAgo},
		{7, "user:42", now.Add(-time.Minute)},
		{7, "user:42", now.Add(-5 * time.Minute)},
		{7, "user:42", now.Add(-5*time.Minute - time.Microsecond)},
		{8, "user:42", monthAgo.Add(-time.Microsecond)},
		{7, "user:99", monthAgo.Add(-time.Microsecond)},
	} {
		id := uuid.New()
		ids = append(ids, id)
		if err := sources.SaveMessage(t.Context(), domain.SourceMessage{ID: id, AccountID: item.account, Source: item.source,
			MessageID: i + 1, SentAt: item.sentAt, Text: "Apartment", Payload: []byte(`{}`)}); err != nil {
			t.Fatal(err)
		}
		result := validListingResult()
		result.ID, result.SourceMessageID, result.Listing.ID = uuid.New(), id, uuid.New()
		if err := listings.SaveResult(t.Context(), result); err != nil {
			t.Fatal(err)
		}
	}
	if err := sources.SaveCursor(t.Context(), domain.SourceCursor{AccountID: 7, Source: "user:42", MessageID: 999}); err != nil {
		t.Fatal(err)
	}
	if err := sources.PruneExpired(t.Context(), 7, "user:42", now); err != nil {
		t.Fatal(err)
	}
	for _, table := range []string{"source_messages", "listings", "listing_parse_results"} {
		var count int
		if err := connection.QueryRow(t.Context(), "SELECT count(*) FROM "+table).Scan(&count); err != nil || count != 6 {
			t.Fatal("retention removed newer data, another source or failed to cascade", table, count, err)
		}
	}
	if cursor, err := sources.ReadCursor(t.Context(), 7, "user:42"); err != nil || cursor.MessageID != 999 {
		t.Fatal("retention reset the source cursor", cursor, err)
	}
	pending, err := listings.ReadPending(t.Context(), 7, "user:42", "berlinflatsbot", "next", now.Add(-domain.SourceMessageMaxAge))
	if err != nil || len(pending) != 2 || pending[0].ID != ids[2] || pending[1].ID != ids[3] {
		t.Fatal("stale messages entered the parse queue or fresh messages were skipped", pending, err)
	}
}

func TestSourceRetentionClampsCalendarMonth(t *testing.T) {
	db := newPostgresTestDatabase(t)
	connection, err := db.pool.Acquire(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer connection.Release()
	if _, err := connection.Exec(t.Context(), "SET TIME ZONE 'UTC'"); err != nil {
		t.Fatal(err)
	}
	repo := NewPostgresSourceRepository(connection)
	now := time.Date(2027, time.March, 31, 12, 0, 0, 0, time.UTC)
	boundary := time.Date(2027, time.February, 28, 12, 0, 0, 0, time.UTC)
	for i, sentAt := range []time.Time{boundary.Add(-time.Microsecond), boundary} {
		if err := repo.SaveMessage(t.Context(), domain.SourceMessage{AccountID: 7, Source: "user:42", MessageID: i + 1,
			SentAt: sentAt, Text: "Apartment", Payload: []byte(`{}`)}); err != nil {
			t.Fatal(err)
		}
	}
	if err := repo.PruneExpired(t.Context(), 7, "user:42", now); err != nil {
		t.Fatal(err)
	}
	var count int
	if err := connection.QueryRow(t.Context(), "SELECT count(*) FROM source_messages WHERE message_id = 2").Scan(&count); err != nil || count != 1 {
		t.Fatal("month-end retention deleted the boundary message", count, err)
	}
	if err := connection.QueryRow(t.Context(), "SELECT count(*) FROM source_messages").Scan(&count); err != nil || count != 1 {
		t.Fatal("month-end retention kept an expired message", count, err)
	}
}
