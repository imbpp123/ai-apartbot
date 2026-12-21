package repository

import (
	"crypto/rand"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"apartbot/internal/adapters/berlinflats"
	"apartbot/internal/domain"
	"apartbot/internal/service"
)

func saveLocalitySource(t *testing.T, db *postgresTestDatabase, source string, number int, address string) {
	t.Helper()
	message := domain.SourceMessage{ID: uuid.New(), AccountID: 7, Source: source, MessageID: number, SentAt: time.Now(), Payload: []byte(`{}`),
		Text: fmt.Sprintf("Long term: 2 rooms for €950 flat offering at %s, Berlin. https://www.immobilienscout24.de/expose/%d", address, number)}
	if err := NewPostgresSourceRepository(db.pool).SaveMessage(t.Context(), message); err != nil {
		t.Fatal(err)
	}
}

func TestLocalityPipelineFromSourceMessage(t *testing.T) {
	for _, tc := range []struct {
		selected, address string
		listingNumber     int
	}{
		{"Prenzlauer Berg", "Prenzlauer Berg", 1},
		{"Pankow", "Pankow (Ortsteil)", 3},
	} {
		t.Run(tc.selected, func(t *testing.T) {
			db := newPostgresTestDatabase(t)
			user := saveMatchingSubscription(t, db, "42", "active", domain.ApartmentFilter{Location: []string{tc.selected}, NotificationLanguage: "ru"})
			for i, address := range []string{"Prenzlauer Berg", "Weißensee", "Pankow (Ortsteil)", "Pankow", "Prenzlauer Berg, Weißensee"} {
				saveLocalitySource(t, db, "user:42", i+1, address)
			}
			parser := service.NewListingProcessor(NewPostgresListingRepository(db.pool), map[string]service.ListingParser{"berlinflatsbot": berlinflats.Parser{}}, rand.Reader)
			if err := parser.Process(t.Context(), "berlinflatsbot", 7, "user:42"); err != nil {
				t.Fatal(err)
			}
			var localities []string
			if err := db.pool.QueryRow(t.Context(), `SELECT array_agg(array_to_string(l.localities, ',') ORDER BY m.message_id) FROM listings l
				JOIN source_messages m ON m.id=l.source_message_id`).Scan(&localities); err != nil || !slices.Equal(localities, []string{"Prenzlauer Berg", "Weißensee", "Pankow", "", ""}) {
				t.Fatal("raw source locality was lost or guessed", localities, err)
			}
			matcher := service.NewMatchingProcessor(NewPostgresMatchingRepository(db.pool), rand.Reader)
			if err := matcher.Process(t.Context(), 7, "user:42"); err != nil || notificationCount(t, db) != 1 {
				t.Fatal("matching selected a parent district or unknown locality", err)
			}
			var recipient uuid.UUID
			var url, selection string
			if err := db.pool.QueryRow(t.Context(), `SELECT user_id, url, filter_snapshot->'conditions'->'location'->>0
				FROM listing_notifications`).Scan(&recipient, &url, &selection); err != nil || recipient != user.ID || selection != tc.selected || url != fmt.Sprintf("https://www.immobilienscout24.de/expose/%d", tc.listingNumber) {
				t.Fatal("wrong notification or locality snapshot", recipient, url, selection, err)
			}
			sender := &deliverySenderStub{}
			delivery := service.NewNotificationDelivery(NewPostgresNotificationDelivery(db.pool), sender, rand.Reader)
			if worked, err := delivery.ProcessOne(t.Context()); err != nil || !worked || sender.calls != 1 || !strings.Contains(sender.text, "Адрес: "+tc.address+", Berlin") {
				t.Fatal("stored locality did not reach delivery", worked, sender.calls, sender.text, err)
			}
			if status, _, _ := readDeliveryStatus(t, db); status != "sent" {
				t.Fatal("notification was not recorded as sent", status)
			}
			if err := matcher.Process(t.Context(), 7, "user:42"); err != nil || notificationCount(t, db) != 1 {
				t.Fatal("processed messages created duplicate notifications", err)
			}
		})
	}
}

func TestDeliveryRechecksCurrentLocality(t *testing.T) {
	for _, changed := range []bool{false, true} {
		t.Run(fmt.Sprint(changed), func(t *testing.T) {
			db := newPostgresTestDatabase(t)
			user := saveMatchingSubscription(t, db, "42", "active", domain.ApartmentFilter{Location: []string{"Pankow"}})
			saveLocalitySource(t, db, "user:42", 1, "Pankow (Ortsteil)")
			parser := service.NewListingProcessor(NewPostgresListingRepository(db.pool), map[string]service.ListingParser{"berlinflatsbot": berlinflats.Parser{}}, rand.Reader)
			if err := parser.Process(t.Context(), "berlinflatsbot", 7, "user:42"); err != nil {
				t.Fatal(err)
			}
			if err := service.NewMatchingProcessor(NewPostgresMatchingRepository(db.pool), rand.Reader).Process(t.Context(), 7, "user:42"); err != nil || notificationCount(t, db) != 1 {
				t.Fatal("source message did not create a notification", err)
			}
			sender := &deliverySenderStub{before: func() {
				if changed {
					if err := NewPostgresFilterRepository(db.pool).SaveActive(t.Context(), user.ID, domain.ApartmentFilter{Location: []string{"Prenzlauer Berg"}}); err != nil {
						t.Fatal(err)
					}
				}
			}}
			if worked, err := service.NewNotificationDelivery(NewPostgresNotificationDelivery(db.pool), sender, rand.Reader).ProcessOne(t.Context()); err != nil || !worked {
				t.Fatal("delivery did not process the queued listing", worked, err)
			}
			wantStatus, wantCalls := "sent", 1
			if changed {
				wantStatus, wantCalls = "cancelled", 0
			}
			if status, _, _ := readDeliveryStatus(t, db); status != wantStatus || sender.calls != wantCalls {
				t.Fatal("delivery used a stale locality filter", status, sender.calls)
			}
		})
	}
}

func TestAcceptancePipelineUsesExactLocality(t *testing.T) {
	db := newPostgresTestDatabase(t)
	saveMatchingSubscription(t, db, "7", "active", domain.ApartmentFilter{Location: []string{"Prenzlauer Berg"}})
	for i, address := range []string{"Prenzlauer Berg", "Weißensee", "Pankow"} {
		saveLocalitySource(t, db, "channel:42", i+1, address)
	}
	processor := service.NewAcceptanceProcessor(NewPostgresAcceptanceRepository(db.pool), berlinflats.Parser{}, rand.Reader)
	if err := processor.Process(t.Context(), 7, "channel:42"); err != nil {
		t.Fatal(err)
	}
	var outcomes []string
	if err := db.pool.QueryRow(t.Context(), `SELECT array_agg(n.acceptance_status || ':' || n.acceptance_reason ORDER BY m.message_id)
		FROM listing_notifications n JOIN source_messages m ON m.id=n.source_message_id`).Scan(&outcomes); err != nil || !slices.Equal(outcomes, []string{"matched:", "not_matched:locality", "insufficient_data:unknown_locality"}) {
		t.Fatal("acceptance pipeline used district matching", outcomes, err)
	}
	sender := &acceptanceSenderStub{}
	delivery := service.NewNotificationDelivery(NewPostgresNotificationDelivery(db.pool), sender, rand.Reader)
	for range 3 {
		if worked, err := delivery.ProcessOne(t.Context()); err != nil || !worked {
			t.Fatal("acceptance report was not delivered", worked, err)
		}
	}
	if len(sender.texts) != 3 || !strings.Contains(sender.texts[1], "часть района не входит в выбранные") || !strings.Contains(sender.texts[2], "часть района не определена") {
		t.Fatal("acceptance delivery lost locality reasons", sender.texts)
	}
}

func TestSeveralLocalitiesRoundTripAndMatch(t *testing.T) {
	db := newPostgresTestDatabase(t)
	wedding := saveMatchingSubscription(t, db, "42", "active", domain.ApartmentFilter{Location: []string{"Wedding"}})
	saveMatchingSubscription(t, db, "43", "active", domain.ApartmentFilter{Location: []string{"Pankow"}})
	several := saveMatchingListing(t, db, 1, time.Now().UTC(), "https://example.com/1")
	several.Listing.Localities = []string{"Mitte", "Wedding"}
	unknown := saveMatchingListing(t, db, 2, time.Now().UTC(), "https://example.com/2")
	unknown.Listing.Localities = nil
	for _, result := range []domain.ListingParseResult{several, unknown} {
		if err := NewPostgresListingRepository(db.pool).SaveResult(t.Context(), result); err != nil {
			t.Fatal(err)
		}
	}

	var saved []string
	if err := db.pool.QueryRow(t.Context(), `SELECT array_agg(l.localities::text ORDER BY m.message_id) FROM listings l
		JOIN source_messages m ON m.id=l.source_message_id`).Scan(&saved); err != nil || !slices.Equal(saved, []string{"{Mitte,Wedding}", "{}"}) {
		t.Fatal("localities were not saved as lists", saved, err)
	}

	if err := service.NewMatchingProcessor(NewPostgresMatchingRepository(db.pool), rand.Reader).Process(t.Context(), 7, "user:42"); err != nil {
		t.Fatal(err)
	}

	var recipient, listingID uuid.UUID
	if err := db.pool.QueryRow(t.Context(), "SELECT user_id, listing_id FROM listing_notifications").Scan(&recipient, &listingID); err != nil || recipient != wedding.ID || listingID != several.Listing.ID {
		t.Fatal("several localities did not match exactly the Wedding filter", recipient, listingID, err)
	}
}
