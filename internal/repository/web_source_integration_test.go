package repository

import (
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"

	"apartbot/internal/domain"
)

func webOffer(key string, seenAt time.Time) domain.SourceMessage {
	return domain.SourceMessage{ID: uuid.New(), AccountID: 0, Source: "stadtundland", SentAt: seenAt,
		Payload: []byte(`{"key":"` + key + `"}`), ExternalKey: key}
}

type webSourceRow struct {
	messageID int
	key       string
}

func readWebSourceRows(t *testing.T, db *postgresTestDatabase) []webSourceRow {
	t.Helper()
	rows, err := db.pool.Query(t.Context(), `SELECT message_id, external_key FROM source_messages
		WHERE account_id = 0 AND source = 'stadtundland' ORDER BY message_id`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()

	var result []webSourceRow
	for rows.Next() {
		var row webSourceRow
		if err := rows.Scan(&row.messageID, &row.key); err != nil {
			t.Fatal(err)
		}

		result = append(result, row)
	}

	return result
}

func countSourceKeys(t *testing.T, db *postgresTestDatabase) int {
	t.Helper()
	var count int
	if err := db.pool.QueryRow(t.Context(), "SELECT count(*) FROM source_keys").Scan(&count); err != nil {
		t.Fatal(err)
	}

	return count
}

func TestWebSourceSavesOnlyNewKeys(t *testing.T) {
	db := newPostgresTestDatabase(t)
	repo := NewPostgresWebSourceRepository(db.pool)
	now := time.Now().UTC().Truncate(time.Second)

	saved, err := repo.SaveOffers(t.Context(), 0, "stadtundland", []domain.SourceMessage{webOffer("a", now), webOffer("b", now), webOffer("a", now)}, []string{"a", "b"}, now)
	if err != nil || saved != 2 {
		t.Fatal("first save", saved, err)
	}

	known, err := repo.KnownKeys(t.Context(), 0, "stadtundland", []string{"a", "b", "c"})
	if err != nil || !known["a"] || !known["b"] || known["c"] || len(known) != 2 {
		t.Fatal("wrong known keys", known, err)
	}

	saved, err = repo.SaveOffers(t.Context(), 0, "stadtundland", []domain.SourceMessage{webOffer("a", now), webOffer("c", now)}, []string{"a", "c"}, now.Add(time.Minute))
	if err != nil || saved != 1 {
		t.Fatal("second save", saved, err)
	}

	rows := readWebSourceRows(t, db)
	if !slices.Equal(rows, []webSourceRow{{1, "a"}, {2, "b"}, {3, "c"}}) || countSourceKeys(t, db) != 3 {
		t.Fatal("same key saved twice or wrong numbering", rows)
	}

	cursor, err := NewPostgresSourceRepository(db.pool).ReadCursor(t.Context(), 0, "stadtundland")
	if err != nil || cursor.MessageID != 3 {
		t.Fatal("cursor not moved", cursor, err)
	}

	var first, last time.Time
	if err := db.pool.QueryRow(t.Context(), "SELECT first_seen_at, last_seen_at FROM source_keys WHERE external_key = 'a'").Scan(&first, &last); err != nil ||
		!first.Equal(now) || !last.Equal(now.Add(time.Minute)) {
		t.Fatal("seen times not kept", first, last, err)
	}

	if known, err := repo.KnownKeys(t.Context(), 0, "other", []string{"a"}); err != nil || len(known) != 0 {
		t.Fatal("keys leaked between sources", known, err)
	}

	if known, err := repo.KnownKeys(t.Context(), 0, "stadtundland", nil); err != nil || len(known) != 0 {
		t.Fatal("empty key list", known, err)
	}
}

func TestWebSourceOfferOnlineAfterMessagePruneIsNotSavedAgain(t *testing.T) {
	db := newPostgresTestDatabase(t)
	repo := NewPostgresWebSourceRepository(db.pool)
	start := time.Date(2026, time.November, 1, 12, 0, 0, 0, time.UTC)
	if _, err := repo.SaveOffers(t.Context(), 0, "stadtundland", []domain.SourceMessage{webOffer("a", start)}, []string{"a"}, start); err != nil {
		t.Fatal(err)
	}

	later := start.AddDate(1, 0, 2)
	if err := repo.PruneExpired(t.Context(), 0, "stadtundland", later); err != nil {
		t.Fatal(err)
	}

	if rows := readWebSourceRows(t, db); len(rows) != 0 {
		t.Fatal("old message was kept", rows)
	}

	if _, err := repo.SaveOffers(t.Context(), 0, "stadtundland", nil, []string{"a"}, later); err != nil {
		t.Fatal(err)
	}

	if err := repo.PruneKeys(t.Context(), 0, "stadtundland", later); err != nil {
		t.Fatal(err)
	}

	saved, err := repo.SaveOffers(t.Context(), 0, "stadtundland", []domain.SourceMessage{webOffer("a", later)}, []string{"a"}, later)
	if err != nil || saved != 0 || countSourceKeys(t, db) != 1 {
		t.Fatal("offer still online was saved again", saved, err)
	}
}

func TestWebSourcePrunesKeysNotSeenForAMonth(t *testing.T) {
	db := newPostgresTestDatabase(t)
	repo := NewPostgresWebSourceRepository(db.pool)
	start := time.Date(2026, time.November, 1, 12, 0, 0, 0, time.UTC)
	if _, err := repo.SaveOffers(t.Context(), 0, "stadtundland", []domain.SourceMessage{webOffer("old", start), webOffer("fresh", start)}, []string{"old", "fresh"}, start); err != nil {
		t.Fatal(err)
	}

	if _, err := repo.SaveOffers(t.Context(), 0, "stadtundland", nil, []string{"fresh"}, start.AddDate(0, 0, 20)); err != nil {
		t.Fatal(err)
	}

	if err := repo.PruneKeys(t.Context(), 0, "stadtundland", start.AddDate(0, 1, 1)); err != nil {
		t.Fatal(err)
	}

	known, err := repo.KnownKeys(t.Context(), 0, "stadtundland", []string{"old", "fresh"})
	if err != nil || known["old"] || !known["fresh"] {
		t.Fatal("wrong keys after pruning", known, err)
	}

	cursor, err := NewPostgresSourceRepository(db.pool).ReadCursor(t.Context(), 0, "stadtundland")
	if err != nil || cursor.MessageID != 2 {
		t.Fatal("pruning changed the cursor", cursor, err)
	}
}

func TestWebSourceRejectsOfferWithoutKey(t *testing.T) {
	db := newPostgresTestDatabase(t)
	repo := NewPostgresWebSourceRepository(db.pool)
	now := time.Now().UTC()
	if _, err := repo.SaveOffers(t.Context(), 0, "stadtundland", []domain.SourceMessage{webOffer("a", now), webOffer("", now)}, nil, now); err == nil {
		t.Fatal("offer without key accepted")
	}

	if rows := readWebSourceRows(t, db); len(rows) != 0 || countSourceKeys(t, db) != 0 {
		t.Fatal("failed save was not rolled back", rows)
	}
}
