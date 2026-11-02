package migrations

import (
	"testing"

	"github.com/google/uuid"
)

func TestListingNotificationsMigrationPreservesFilters(t *testing.T) {
	d := newTestDatabase(t)
	provider := d.provider(t)
	if _, err := provider.UpTo(d.ctx, 12); err != nil {
		t.Fatal(err)
	}
	userID, filterID := uuid.NewString(), uuid.NewString()
	d.exec(t, "INSERT INTO users (id, telegram_id) VALUES ($1, '42')", userID)
	d.exec(t, "INSERT INTO filters (id, user_id, state, rooms_min, rooms_max) VALUES ($1, $2, 'active', 2, 2)", filterID, userID)
	if _, err := provider.UpTo(d.ctx, 13); err != nil {
		t.Fatal(err)
	}
	var id, language string
	var min, max int
	if err := d.db.QueryRowContext(d.ctx, "SELECT id, rooms_min, rooms_max, notification_language FROM filters WHERE user_id = $1", userID).
		Scan(&id, &min, &max, &language); err != nil || id != filterID || min != 2 || max != 2 || language != "en" {
		t.Fatal("migration changed legacy filter conditions", id, min, max, language, err)
	}
	var noDefault bool
	if err := d.db.QueryRowContext(d.ctx, `SELECT column_default IS NULL FROM information_schema.columns
		WHERE table_schema = current_schema() AND table_name = 'listing_notifications' AND column_name = 'id'`).Scan(&noDefault); err != nil || !noDefault {
		t.Fatal("notification ID has a database default", err)
	}
	d.reject(t, "23514", "UPDATE filters SET notification_language = 'unknown' WHERE id = $1", filterID)
	if _, err := provider.Down(d.ctx); err != nil {
		t.Fatal(err)
	}
	if err := d.db.QueryRowContext(d.ctx, "SELECT id FROM filters WHERE user_id = $1", userID).Scan(&id); err != nil || id != filterID {
		t.Fatal("rollback changed the filter identity", err)
	}
}
