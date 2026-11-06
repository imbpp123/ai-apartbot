package migrations

import (
	"testing"

	"github.com/google/uuid"
)

func TestListingLocalitiesMigration(t *testing.T) {
	d := newTestDatabase(t)
	provider := d.provider(t)
	if _, err := provider.UpTo(d.ctx, 15); err != nil {
		t.Fatal(err)
	}
	userID, filterID, messageID, listingID := uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString()
	d.exec(t, "INSERT INTO users (id, telegram_id) VALUES ($1, '42')", userID)
	d.exec(t, "INSERT INTO filters (id, user_id, state, location) VALUES ($1, $2, 'active', ARRAY['Pankow','Friedrichshain-Kreuzberg'])", filterID, userID)
	d.exec(t, `INSERT INTO source_messages (id, account_id, source, message_id, sent_at, text, payload)
		VALUES ($1, 7, 'user:42', 1, now(), 'Original source', '{}')`, messageID)
	d.exec(t, `INSERT INTO listings (id, source_message_id, rental_period, rooms, price_eur, address, url, external_id, paywall, district)
		VALUES ($1, $2, 'long', 2, 950, 'Prenzlauer Berg, Berlin', 'https://example.com/1', '1', false, 'Pankow')`, listingID, messageID)
	if _, err := provider.UpTo(d.ctx, 17); err != nil {
		t.Fatal(err)
	}
	var id, locality, address string
	if err := d.db.QueryRowContext(d.ctx, "SELECT id, locality, address FROM listings WHERE id=$1", listingID).Scan(&id, &locality, &address); err != nil || id != listingID || locality != "" || address != "Prenzlauer Berg, Berlin" {
		t.Fatal("old district became a locality or listing data changed", id, locality, address, err)
	}
	var filter string
	if err := d.db.QueryRowContext(d.ctx, "SELECT location::text FROM filters WHERE id=$1", filterID).Scan(&filter); err != nil || filter != "{Pankow,Friedrichshain-Kreuzberg}" {
		t.Fatal("migration changed filter preferences", filter, err)
	}
	d.exec(t, "UPDATE listings SET locality='Prenzlauer Berg' WHERE id=$1", listingID)
	if _, err := provider.Down(d.ctx); err != nil {
		t.Fatal(err)
	}
	if err := d.db.QueryRowContext(d.ctx, "SELECT id, district, address FROM listings WHERE id=$1", listingID).Scan(&id, &locality, &address); err != nil || id != listingID || locality != "" || address != "Prenzlauer Berg, Berlin" {
		t.Fatal("rollback treated a locality as a district or changed listing data", id, locality, address, err)
	}
}
