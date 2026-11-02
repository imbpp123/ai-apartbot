package migrations

import (
	"testing"

	"github.com/google/uuid"
)

func TestNotificationDeliveryMigration(t *testing.T) {
	d := newTestDatabase(t)
	provider := d.provider(t)
	if _, err := provider.UpTo(d.ctx, 13); err != nil {
		t.Fatal(err)
	}
	userID, sourceID, listingID, notificationID := uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString()
	d.exec(t, "INSERT INTO users (id, telegram_id) VALUES ($1, '42')", userID)
	d.exec(t, `INSERT INTO source_messages (id, account_id, source, message_id, sent_at, text, payload)
		VALUES ($1, 7, 'user:42', 1, now(), 'Source', '{}')`, sourceID)
	d.exec(t, `INSERT INTO listings (id, source_message_id, rental_period, rooms, price_eur, address, url, external_id, paywall)
		VALUES ($1, $2, 'long', 2.5, 1200, 'Mitte, Berlin', 'https://example.com/1', '1', false)`, listingID, sourceID)
	d.exec(t, `INSERT INTO listing_notifications (id, user_id, listing_id, telegram_id, url, filter_snapshot, text, created_at, expires_at, status)
		VALUES ($1, $2, $3, '42', 'https://example.com/1', '{}', 'Prepared', now(), now() + interval '5 minutes', 'pending')`, notificationID, userID, listingID)
	if _, err := provider.UpTo(d.ctx, 14); err != nil {
		t.Fatal(err)
	}
	var id, text, status string
	var attempts int
	if err := d.db.QueryRowContext(d.ctx, "SELECT id, text, status, attempts FROM listing_notifications").Scan(&id, &text, &status, &attempts); err != nil || id != notificationID || text != "Prepared" || status != "pending" || attempts != 0 {
		t.Fatal("migration changed a ready notification", id, text, status, attempts, err)
	}
	for _, query := range []string{
		"UPDATE listing_notifications SET status = 'sending'",
		"UPDATE listing_notifications SET status = 'sent', sent_at = now()",
		"UPDATE listing_notifications SET attempts = -1",
		"UPDATE listing_notifications SET claim_token = '00000000-0000-4000-8000-000000000001'",
	} {
		d.reject(t, "23514", query)
	}
	d.exec(t, "UPDATE listing_notifications SET status = 'sent', sent_at = now(), telegram_message_id = 77")
	if _, err := provider.Down(d.ctx); err != nil {
		t.Fatal(err)
	}
	if err := d.db.QueryRowContext(d.ctx, "SELECT id, status FROM listing_notifications").Scan(&id, &status); err != nil || id != notificationID || status != "pending" {
		t.Fatal("rollback did not preserve notification identity", id, status, err)
	}
}
