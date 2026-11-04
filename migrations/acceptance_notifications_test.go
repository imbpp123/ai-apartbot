package migrations

import (
	"testing"

	"github.com/google/uuid"
)

func TestAcceptanceNotificationMigration(t *testing.T) {
	d := newTestDatabase(t)
	provider := d.provider(t)
	if _, err := provider.UpTo(d.ctx, 14); err != nil {
		t.Fatal(err)
	}
	userID, listingID, sourceID, otherSourceID, normalID := uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString()
	d.exec(t, "INSERT INTO users (id, telegram_id) VALUES ($1, '7')", userID)
	d.exec(t, `INSERT INTO source_messages (id, account_id, source, message_id, sent_at, text, payload)
		VALUES ($1, 7, 'channel:42', 1, now(), 'First', '{}'), ($2, 7, 'channel:42', 2, now(), 'Second', '{}')`, sourceID, otherSourceID)
	d.exec(t, `INSERT INTO listings (id, source_message_id, rental_period, rooms, price_eur, address, url, external_id, paywall)
		VALUES ($1, $2, 'long', 2, 950, 'Pankow, Berlin', 'https://example.com/1', '1', false)`, listingID, sourceID)
	d.exec(t, `INSERT INTO listing_notifications (id, user_id, listing_id, telegram_id, url, filter_snapshot, text, created_at, expires_at, status)
		VALUES ($1, $2, $3, '7', 'https://example.com/1', '{}', 'Normal', now(), now() + interval '5 minutes', 'pending')`, normalID, userID, listingID)
	if _, err := provider.UpTo(d.ctx, 15); err != nil {
		t.Fatal(err)
	}
	for _, source := range []string{sourceID, otherSourceID} {
		d.exec(t, `INSERT INTO listing_notifications (id, user_id, telegram_id, url, filter_snapshot, text, created_at, expires_at, status, kind, source_message_id, acceptance_status)
			VALUES ($1, $2, '7', 'https://example.com/1', '{}', 'Test', now(), now() + interval '5 minutes', 'pending', 'acceptance', $3, 'parse_error')`, uuid.NewString(), userID, source)
	}
	d.reject(t, "23505", `INSERT INTO listing_notifications (id, user_id, listing_id, telegram_id, url, filter_snapshot, text, created_at, expires_at, status)
		VALUES ($1, $2, $3, '7', 'https://example.com/1', '{}', 'Duplicate', now(), now() + interval '5 minutes', 'pending')`, uuid.NewString(), userID, listingID)
	d.reject(t, "23514", "UPDATE listing_notifications SET source_message_id = NULL WHERE kind = 'acceptance'")
	if _, err := provider.Down(d.ctx); err != nil {
		t.Fatal(err)
	}
	var id string
	var count int
	if err := d.db.QueryRowContext(d.ctx, "SELECT count(*), min(id::text) FROM listing_notifications").Scan(&count, &id); err != nil || count != 1 || id != normalID {
		t.Fatal("rollback changed normal notifications", count, id, err)
	}
}
