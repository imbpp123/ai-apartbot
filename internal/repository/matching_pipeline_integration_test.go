package repository

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"apartbot/internal/adapters/berlinflats"
	"apartbot/internal/domain"
	"apartbot/internal/service"
)

func saveMatchingListing(t *testing.T, db *postgresTestDatabase, messageID int, sentAt time.Time, url string) domain.ListingParseResult {
	t.Helper()
	message := domain.SourceMessage{ID: uuid.New(), AccountID: 7, Source: "user:42", MessageID: messageID, SentAt: sentAt, Text: "Source", Payload: []byte(`{}`)}
	if err := NewPostgresSourceRepository(db.pool).SaveMessage(t.Context(), message); err != nil {
		t.Fatal(err)
	}
	result := validListingResult()
	result.ID, result.SourceMessageID, result.Listing.ID = uuid.New(), message.ID, uuid.New()
	result.Listing.SourceMessageID, result.Listing.URL = message.ID, url
	result.Listing.Address, result.Listing.Localities, result.Listing.Rooms = "Friedenau, Berlin", []string{"Friedenau"}, 2.5
	if err := NewPostgresListingRepository(db.pool).SaveResult(t.Context(), result); err != nil {
		t.Fatal(err)
	}
	return result
}

func saveMatchingSubscription(t *testing.T, db *postgresTestDatabase, telegramID, state string, filter domain.ApartmentFilter) domain.User {
	t.Helper()
	user, err := NewPostgresUserRepository(db.pool).RegisterTelegram(t.Context(), domain.User{ID: uuid.New(), TelegramID: telegramID})
	if err != nil {
		t.Fatal(err)
	}
	repo := NewPostgresFilterRepository(db.pool)
	if state == "active" {
		err = repo.SaveActive(t.Context(), user.ID, filter)
	} else {
		err = repo.SaveEditable(t.Context(), user.ID, filter)
	}
	if err != nil {
		t.Fatal(err)
	}
	return user
}

func notificationCount(t *testing.T, db *postgresTestDatabase) int {
	t.Helper()
	var count int
	if err := db.pool.QueryRow(t.Context(), "SELECT count(*) FROM listing_notifications").Scan(&count); err != nil {
		t.Fatal(err)
	}
	return count
}

func TestMatchingPipelinePersistence(t *testing.T) {
	db := newPostgresTestDatabase(t)
	filter := domain.ApartmentFilter{Rooms: &domain.RoomFilter{Exact: new(2.5)}, Location: []string{"Mitte", "Friedenau"}, NotificationLanguage: "ru"}
	user := saveMatchingSubscription(t, db, "42", "active", filter)
	saveMatchingSubscription(t, db, "43", "active", domain.ApartmentFilter{})
	saveMatchingSubscription(t, db, "44", "active", domain.ApartmentFilter{Price: &domain.IntRange{Max: intPtr(1200)}})
	saveMatchingSubscription(t, db, "45", "active", domain.ApartmentFilter{Space: &domain.IntRange{Min: intPtr(1)}})
	saveMatchingSubscription(t, db, "46", "editable", domain.ApartmentFilter{})
	saveMatchingSubscription(t, db, "47", "active", domain.ApartmentFilter{Rooms: &domain.RoomFilter{Min: intPtr(2), Max: intPtr(2)}})
	saveMatchingSubscription(t, db, "49", "active", domain.ApartmentFilter{Rooms: &domain.RoomFilter{Exact: new(2.0)}})
	url := "https://www.immobilienscout24.de/expose/123"
	result := saveMatchingListing(t, db, 1, time.Now().UTC(), url)
	saveMatchingListing(t, db, 2, time.Now().UTC(), url)
	saveMatchingListing(t, db, 3, time.Now().Add(-6*time.Minute), url+"4")
	review := saveMatchingListing(t, db, 4, time.Now(), url+"5")
	review.Status, review.ReasonCode, review.Reason = "review", "conflicting_rooms", "conflict"
	if err := NewPostgresListingRepository(db.pool).SaveResult(t.Context(), review); err != nil {
		t.Fatal(err)
	}
	store := NewPostgresMatchingRepository(db.pool)
	processor := service.NewMatchingProcessor(store, rand.Reader)
	if err := processor.Process(t.Context(), 7, "user:42"); err != nil {
		t.Fatal(err)
	}
	if count := notificationCount(t, db); count != 3 {
		t.Fatalf("notifications = %d, want 3", count)
	}
	var id uuid.UUID
	var text, status string
	var snapshot []byte
	var created, expires time.Time
	if err := db.pool.QueryRow(t.Context(), `SELECT id, text, status, filter_snapshot, created_at, expires_at
		FROM listing_notifications WHERE user_id = $1`, user.ID).Scan(&id, &text, &status, &snapshot, &created, &expires); err != nil {
		t.Fatal(err)
	}
	var decoded struct {
		ID       uuid.UUID              `json:"id"`
		Language string                 `json:"language"`
		Filter   domain.ApartmentFilter `json:"conditions"`
	}
	if err := json.Unmarshal(snapshot, &decoded); err != nil {
		t.Fatal(err)
	}
	if id.Version() != 4 || !strings.Contains(text, "Срок аренды:") || status != "pending" || decoded.ID == uuid.Nil ||
		decoded.Language != "ru" || !decoded.Filter.Equal(filter) || !expires.After(created) {
		t.Fatal("notification or filter snapshot did not round trip", text, decoded)
	}
	var matched int
	if err := db.pool.QueryRow(t.Context(), "SELECT count(*) FROM listings WHERE matched_parse_at IS NOT NULL").Scan(&matched); err != nil || matched != 2 {
		t.Fatal("old or review listings were matched", matched, err)
	}
	result.Version = "next"
	if err := NewPostgresListingRepository(db.pool).SaveResult(t.Context(), result); err != nil {
		t.Fatal(err)
	}
	if err := processor.Process(t.Context(), 7, "user:42"); err != nil || notificationCount(t, db) != 3 {
		t.Fatal("reprocessing created duplicates", err)
	}
	var after uuid.UUID
	if err := db.pool.QueryRow(t.Context(), "SELECT id FROM listing_notifications WHERE user_id = $1", user.ID).Scan(&after); err != nil || after != id {
		t.Fatal("notification UUID changed", err)
	}
	saveMatchingSubscription(t, db, "48", "active", domain.ApartmentFilter{})
	if err := processor.Process(t.Context(), 7, "user:42"); err != nil || notificationCount(t, db) != 3 {
		t.Fatal("activation replayed processed history", err)
	}
	if _, err := db.pool.Exec(t.Context(), "DELETE FROM source_messages WHERE account_id = 7"); err != nil || notificationCount(t, db) != 0 {
		t.Fatal("source retention did not cascade to notifications", err)
	}
}

func TestMatchingBatchRollbackAndFilterPages(t *testing.T) {
	db := newPostgresTestDatabase(t)
	for i := range 101 {
		saveMatchingSubscription(t, db, fmt.Sprint(i+1), "active", domain.ApartmentFilter{})
	}
	saveMatchingListing(t, db, 1, time.Now(), "https://example.com/1")
	store := NewPostgresMatchingRepository(db.pool)
	failure := errors.New("preparation failed")
	pages := 0
	_, err := store.MatchBatch(t.Context(), 7, "user:42", time.Now().Add(-domain.SourceMessageMaxAge),
		func(listings []domain.MatchingListing, subscriptions []domain.Subscription) ([]domain.Notification, error) {
			pages++
			if pages == 2 {
				return nil, failure
			}
			var notifications []domain.Notification
			for _, subscription := range subscriptions {
				notifications = append(notifications, domain.Notification{ID: uuid.New(), UserID: subscription.UserID, ListingID: listings[0].Listing.ID,
					TelegramID: subscription.TelegramID, URL: listings[0].Listing.URL, FilterSnapshot: subscription.Filter,
					Text: "Prepared", CreatedAt: time.Now(), ExpiresAt: listings[0].SentAt.Add(domain.SourceMessageMaxAge), Status: "pending"})
			}
			return notifications, nil
		})
	if !errors.Is(err, failure) || pages != 2 || notificationCount(t, db) != 0 {
		t.Fatal("partial notifications survived rollback", pages, err)
	}
	var matched *time.Time
	if err := db.pool.QueryRow(t.Context(), "SELECT matched_parse_at FROM listings").Scan(&matched); err != nil || matched != nil {
		t.Fatal("failed batch was marked processed", matched, err)
	}
	if err := service.NewMatchingProcessor(store, rand.Reader).Process(t.Context(), 7, "user:42"); err != nil || notificationCount(t, db) != 101 {
		t.Fatal("retry lost a filter page", err)
	}
}

func TestMatchingLocksActiveFilter(t *testing.T) {
	db := newPostgresTestDatabase(t)
	user := saveMatchingSubscription(t, db, "42", "active", domain.ApartmentFilter{})
	saveMatchingListing(t, db, 1, time.Now(), "https://example.com/1")
	_, err := NewPostgresMatchingRepository(db.pool).MatchBatch(t.Context(), 7, "user:42", time.Now().Add(-domain.SourceMessageMaxAge),
		func(_ []domain.MatchingListing, _ []domain.Subscription) ([]domain.Notification, error) {
			tx, err := db.pool.Begin(t.Context())
			if err != nil {
				return nil, err
			}
			defer func() { _ = tx.Rollback(context.Background()) }()
			if _, err := tx.Exec(t.Context(), "SET LOCAL lock_timeout = '100ms'"); err != nil {
				return nil, err
			}
			_, err = tx.Exec(t.Context(), "UPDATE filters SET price_max = 100 WHERE user_id = $1 AND state = 'active'", user.ID)
			var pgError *pgconn.PgError
			if !errors.As(err, &pgError) || pgError.Code != "55P03" {
				t.Fatalf("active filter was not locked: %v", err)
			}
			return nil, nil
		})
	if err != nil {
		t.Fatal(err)
	}
	if err := NewPostgresFilterRepository(db.pool).SaveActive(t.Context(), user.ID, domain.ApartmentFilter{Price: &domain.IntRange{Max: intPtr(100)}}); err != nil {
		t.Fatal("filter stayed locked after matching", err)
	}
}

func TestMatchingNoRecipientsIsFinal(t *testing.T) {
	db := newPostgresTestDatabase(t)
	saveMatchingListing(t, db, 1, time.Now(), "https://example.com/1")
	processor := service.NewMatchingProcessor(NewPostgresMatchingRepository(db.pool), rand.Reader)
	if err := processor.Process(t.Context(), 7, "other"); err != nil {
		t.Fatal(err)
	}
	if err := processor.Process(t.Context(), 8, "user:42"); err != nil {
		t.Fatal(err)
	}
	var matched *time.Time
	if err := db.pool.QueryRow(t.Context(), "SELECT matched_parse_at FROM listings").Scan(&matched); err != nil || matched != nil {
		t.Fatal("matching crossed source scope", matched, err)
	}
	if err := processor.Process(t.Context(), 7, "user:42"); err != nil {
		t.Fatal(err)
	}
	saveMatchingSubscription(t, db, "42", "active", domain.ApartmentFilter{})
	if err := processor.Process(t.Context(), 7, "user:42"); err != nil || notificationCount(t, db) != 0 {
		t.Fatal("no-recipient batch was replayed", err)
	}
}

func TestParsedSourceCreatesReadyNotification(t *testing.T) {
	db := newPostgresTestDatabase(t)
	saveMatchingSubscription(t, db, "42", "active", domain.ApartmentFilter{
		Rooms: &domain.RoomFilter{Min: intPtr(3), Max: intPtr(4)}, Location: []string{"Friedenau"}, NotificationLanguage: "de",
		Space: &domain.IntRange{Min: intPtr(65), Max: intPtr(65)},
	})
	for i, text := range []string{
		"Long term: 3.5 rooms for €1200 flat offering at Friedrich-Wilhelm-Platz 9, Friedenau, Berlin https://www.immobilienscout24.de/expose/123",
		"Rental period: long term",
		"Unknown source message",
	} {
		if err := NewPostgresSourceRepository(db.pool).SaveMessage(t.Context(), domain.SourceMessage{ID: uuid.New(), AccountID: 7, Source: "user:42",
			MessageID: i + 1, SentAt: time.Now(), Text: text,
			Payload: []byte(`{"Media":{"Webpage":{"URL":"https://www.immobilienscout24.de/expose/123","Description":"3.5 Zimmer - 45.5 qm"}}}`)}); err != nil {
			t.Fatal(err)
		}
	}
	parser := service.NewListingProcessor(NewPostgresListingRepository(db.pool), map[string]service.ListingParser{"berlinflatsbot": berlinflats.Parser{}}, rand.Reader)
	if err := parser.Process(t.Context(), "BerlinFlatsBot", 7, "user:42"); err != nil {
		t.Fatal(err)
	}
	if err := service.NewMatchingProcessor(NewPostgresMatchingRepository(db.pool), rand.Reader).Process(t.Context(), 7, "user:42"); err != nil {
		t.Fatal(err)
	}
	if notificationCount(t, db) != 1 {
		t.Fatal("parsed source did not produce exactly one notification")
	}
	var text, locality string
	var area float64
	if err := db.pool.QueryRow(t.Context(), `SELECT n.text, array_to_string(l.localities, ','), l.area FROM listing_notifications n JOIN listings l ON l.id = n.listing_id`).Scan(&text, &locality, &area); err != nil ||
		locality != "Friedenau" || area != 45.5 || !strings.Contains(text, "Mietdauer:") || !strings.Contains(text, "Zimmer: 3.5") || strings.Contains(text, "Fläche") {
		t.Fatal("parser locality or notification content was lost", text, locality, err)
	}
}

func TestMatchingSkipsLockedListings(t *testing.T) {
	db := newPostgresTestDatabase(t)
	saveMatchingSubscription(t, db, "42", "active", domain.ApartmentFilter{})
	saveMatchingListing(t, db, 1, time.Now(), "https://example.com/1")
	store := NewPostgresMatchingRepository(db.pool)
	_, err := store.MatchBatch(t.Context(), 7, "user:42", time.Now().Add(-domain.SourceMessageMaxAge),
		func(_ []domain.MatchingListing, _ []domain.Subscription) ([]domain.Notification, error) {
			called := false
			more, err := store.MatchBatch(t.Context(), 7, "user:42", time.Now().Add(-domain.SourceMessageMaxAge),
				func([]domain.MatchingListing, []domain.Subscription) ([]domain.Notification, error) {
					called = true
					return nil, nil
				})
			if err != nil || more || called {
				t.Fatal("another batch processed a locked listing", more, called, err)
			}
			return nil, nil
		})
	if err != nil {
		t.Fatal(err)
	}
}

type matchingInterceptDatabase struct {
	matchingDatabase
	beforeSubscriptions func()
}

func (d matchingInterceptDatabase) BeginTx(ctx context.Context, options pgx.TxOptions) (pgx.Tx, error) {
	tx, err := d.matchingDatabase.BeginTx(ctx, options)
	return matchingInterceptTransaction{tx, d.beforeSubscriptions}, err
}

type matchingInterceptTransaction struct {
	pgx.Tx
	beforeSubscriptions func()
}

func (tx matchingInterceptTransaction) Query(ctx context.Context, query string, args ...any) (pgx.Rows, error) {
	if strings.Contains(query, "FROM filters") {
		tx.beforeSubscriptions()
	}
	return tx.Tx.Query(ctx, query, args...)
}

func TestMatchingRetriesConcurrentFilterChange(t *testing.T) {
	db := newPostgresTestDatabase(t)
	user := saveMatchingSubscription(t, db, "42", "active", domain.ApartmentFilter{})
	saveMatchingListing(t, db, 1, time.Now(), "https://example.com/1")
	store := NewPostgresMatchingRepository(matchingInterceptDatabase{db.pool, func() {
		if err := NewPostgresFilterRepository(db.pool).SaveActive(t.Context(), user.ID, domain.ApartmentFilter{Price: &domain.IntRange{Max: intPtr(100)}}); err != nil {
			t.Fatal(err)
		}
	}})
	err := service.NewMatchingProcessor(store, rand.Reader).Process(t.Context(), 7, "user:42")
	var pgError *pgconn.PgError
	if !errors.As(err, &pgError) || pgError.Code != "40001" || notificationCount(t, db) != 0 {
		t.Fatal("stale filter conditions were committed", err)
	}
	if err := service.NewMatchingProcessor(NewPostgresMatchingRepository(db.pool), rand.Reader).Process(t.Context(), 7, "user:42"); err != nil || notificationCount(t, db) != 0 {
		t.Fatal("retry ignored the new filter", err)
	}
}
