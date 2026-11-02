package repository

import (
	"crypto/rand"
	"testing"
	"time"

	"github.com/google/uuid"

	"apartbot/internal/adapters/berlinflats"
	"apartbot/internal/domain"
	"apartbot/internal/service"
)

type parserVersion struct {
	service.ListingParser
	version string
}

func (p parserVersion) Version() string {
	return p.version
}

func TestBerlinFlatsPipelinePersistence(t *testing.T) {
	db := newPostgresTestDatabase(t)
	sources := NewPostgresSourceRepository(db.pool)
	listings := NewPostgresListingRepository(db.pool)
	var ids []uuid.UUID
	texts := []string{
		"Long term: 2 rooms for €1316 flat offering at Am Maselakepark 35, Hakenfelde, Berlin. https://www.immobilienscout24.de/expose/172266257#/",
		"Long term: 3.5 rooms for €1786 flat offering at Meta-London-Str. 14, Hakenfelde, Berlin. https://www.immobilienscout24.de/expose/172266588#/",
		"💲 Long term: 2 rooms for €1280 flat offering at Tiriotstraße 32, Französisch Buchholz, Berlin. This offer is only for paywall accounts https://www.immobilienscout24.de/expose/172264928#/",
		"Short term: 2 rooms for €575 flat offering at Friedrichshain, Berlin. https://www.immobilienscout24.de/expose/172198143#/",
		"Short term: 75 rooms for €600 flat offering at Gensinger strasse 92 92, Friedrichsfelde, Berlin. https://www.immobilienscout24.de/expose/172265184#/",
		"Long term Tauschwohnung: 2 rooms for €620 flat offering at Neukölln (Ortsteil), Berlin https://www.immobilienscout24.de/expose/172261251/",
		"Rental period: long term",
		"Long term: 4 rooms for €950 flat offering at Schwalbenweg 15, Schönefeld, Berlin https://www.livinginberlin.de/angebot/mieten/berlin-schoenefeld/1157",
	}
	for i, text := range texts {
		id := uuid.New()
		ids = append(ids, id)
		if err := sources.SaveMessage(t.Context(), domain.SourceMessage{ID: id, AccountID: 7, Source: "user:42", MessageID: i + 1,
			SentAt: time.Now().UTC(), Text: text, Payload: []byte(`{}`)}); err != nil {
			t.Fatal(err)
		}
	}
	for _, message := range []domain.SourceMessage{
		{AccountID: 8, Source: "user:42", MessageID: 1, SentAt: time.Now(), Text: texts[0], Payload: []byte(`{}`)},
		{AccountID: 7, Source: "user:99", MessageID: 1, SentAt: time.Now(), Text: texts[0], Payload: []byte(`{}`)},
	} {
		if err := sources.SaveMessage(t.Context(), message); err != nil {
			t.Fatal(err)
		}
	}
	processor := service.NewListingProcessor(listings, map[string]service.ListingParser{"berlinflatsbot": berlinflats.Parser{}}, rand.Reader)
	if err := processor.Process(t.Context(), "BerlinFlatsBot", 7, "user:42"); err != nil {
		t.Fatal(err)
	}
	var listingCount, resultCount int
	if err := db.pool.QueryRow(t.Context(), "SELECT (SELECT count(*) FROM listings), (SELECT count(*) FROM listing_parse_results)").Scan(&listingCount, &resultCount); err != nil || listingCount != 6 || resultCount != 8 {
		t.Fatal("wrong parsed and reviewed counts", listingCount, resultCount, err)
	}
	var rooms float64
	var listingID, resultID uuid.UUID
	if err := db.pool.QueryRow(t.Context(), `SELECT l.id, l.rooms, p.id FROM listings l JOIN listing_parse_results p USING (source_message_id)
		WHERE l.source_message_id = $1`, ids[1]).Scan(&listingID, &rooms, &resultID); err != nil || rooms != 3.5 || listingID == uuid.Nil || resultID == uuid.Nil {
		t.Fatal("fractional rooms or UUIDs were lost", rooms, err)
	}
	var status, reason, original string
	if err := db.pool.QueryRow(t.Context(), `SELECT p.status, p.reason_code, m.text FROM listing_parse_results p
		JOIN source_messages m ON m.id = p.source_message_id WHERE m.id = $1`, ids[4]).Scan(&status, &reason, &original); err != nil || status != "review" || reason != "invalid_rooms" || original != texts[4] {
		t.Fatal("bad source data was not kept for review", status, reason, err)
	}
	var exchange bool
	if err := db.pool.QueryRow(t.Context(), "SELECT exchange_required FROM listings WHERE source_message_id = $1", ids[5]).Scan(&exchange); err != nil || !exchange {
		t.Fatal("exchange requirement was lost", exchange, err)
	}
	if err := db.pool.QueryRow(t.Context(), "SELECT status, reason_code FROM listing_parse_results WHERE source_message_id = $1", ids[6]).Scan(&status, &reason); err != nil || status != "ignored" || reason != "not_listing" {
		t.Fatal("service message was not ignored", status, reason, err)
	}
	if pending, err := listings.ReadPending(t.Context(), 7, "user:42", "berlinflatsbot", (berlinflats.Parser{}).Version(), time.Now().Add(-domain.SourceMessageMaxAge)); err != nil || len(pending) != 0 {
		t.Fatal("completed messages were retried", pending, err)
	}
	if _, err := db.pool.Exec(t.Context(), "UPDATE listing_parse_results SET status = 'pending' WHERE source_message_id = $1", ids[1]); err != nil {
		t.Fatal(err)
	}
	if err := processor.Process(t.Context(), "BerlinFlatsBot", 7, "user:42"); err != nil {
		t.Fatal(err)
	}
	updated := service.NewListingProcessor(listings, map[string]service.ListingParser{"berlinflatsbot": parserVersion{berlinflats.Parser{}, "next"}}, rand.Reader)
	if err := updated.Process(t.Context(), "BerlinFlatsBot", 7, "user:42"); err != nil {
		t.Fatal(err)
	}
	var newListingID, newResultID uuid.UUID
	var version string
	if err := db.pool.QueryRow(t.Context(), `SELECT l.id, p.id, p.version FROM listings l JOIN listing_parse_results p USING (source_message_id)
		WHERE l.source_message_id = $1`, ids[1]).Scan(&newListingID, &newResultID, &version); err != nil || newListingID != listingID || newResultID != resultID || version != "next" {
		t.Fatal("reprocessing replaced UUIDs or kept the old parser version", err)
	}
}

func TestListingResultIsAtomic(t *testing.T) {
	db := newPostgresTestDatabase(t)
	id := uuid.New()
	if err := NewPostgresSourceRepository(db.pool).SaveMessage(t.Context(), domain.SourceMessage{ID: id, AccountID: 7,
		Source: "user:42", MessageID: 1, SentAt: time.Now().UTC(), Text: "Raw", Payload: []byte(`{}`)}); err != nil {
		t.Fatal(err)
	}
	repo := NewPostgresListingRepository(db.pool)
	result := validListingResult()
	result.SourceMessageID, result.Parser = id, ""
	if err := repo.SaveResult(t.Context(), result); err == nil {
		t.Fatal("invalid parse result was accepted")
	}
	var count int
	if err := db.pool.QueryRow(t.Context(), "SELECT count(*) FROM listings").Scan(&count); err != nil || count != 0 {
		t.Fatal("failed result left a partial listing", count, err)
	}
	if pending, err := repo.ReadPending(t.Context(), 7, "user:42", "berlinflatsbot", (berlinflats.Parser{}).Version(), time.Now().Add(-domain.SourceMessageMaxAge)); err != nil || len(pending) != 1 {
		t.Fatal("failed save removed the message from the queue", pending, err)
	}
}

func TestRoomConflictQuarantinesPreviouslyParsedListing(t *testing.T) {
	db := newPostgresTestDatabase(t)
	id := uuid.New()
	message := domain.SourceMessage{ID: id, AccountID: 7, Source: "user:42", MessageID: 1,
		SentAt:  time.Now().UTC(),
		Text:    "Long term: 4 rooms for €1586 flat offering at Friedrich-Wilhelm-Platz 9, Friedenau, Berlin https://www.immobilienscout24.de/expose/120342548/",
		Payload: []byte(`{"Media":{"Webpage":{"URL":"https://www.immobilienscout24.de/expose/120342548/","Description":"3 Zimmer - 122 qm"}}}`)}
	if err := NewPostgresSourceRepository(db.pool).SaveMessage(t.Context(), message); err != nil {
		t.Fatal(err)
	}
	repo := NewPostgresListingRepository(db.pool)
	old := validListingResult()
	old.SourceMessageID, old.Version = id, "2"
	if err := repo.SaveResult(t.Context(), old); err != nil {
		t.Fatal(err)
	}
	processor := service.NewListingProcessor(repo, map[string]service.ListingParser{"berlinflatsbot": berlinflats.Parser{}}, rand.Reader)
	if err := processor.Process(t.Context(), "BerlinFlatsBot", 7, "user:42"); err != nil {
		t.Fatal(err)
	}
	var resultID, listingID uuid.UUID
	var status, reason, version string
	if err := db.pool.QueryRow(t.Context(), `SELECT p.id, l.id, p.status, p.reason_code, p.version
		FROM listing_parse_results p JOIN listings l USING (source_message_id)
		WHERE p.source_message_id = $1`, id).Scan(&resultID, &listingID, &status, &reason, &version); err != nil || resultID != old.ID || listingID != old.Listing.ID || status != "review" || reason != "conflicting_rooms" || version != (berlinflats.Parser{}).Version() {
		t.Fatal("old listing was not marked for review or its IDs were replaced", status, reason, err)
	}
	if pending, err := repo.ReadPending(t.Context(), 7, "user:42", "berlinflatsbot", (berlinflats.Parser{}).Version(), time.Now().Add(-domain.SourceMessageMaxAge)); err != nil || len(pending) != 0 {
		t.Fatal("conflict was left in an automatic retry loop", pending, err)
	}
}
