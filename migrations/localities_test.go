package migrations

import (
	"strconv"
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

func TestListingLocalityListsMigration(t *testing.T) {
	d := newTestDatabase(t)
	provider := d.provider(t)
	if _, err := provider.UpTo(d.ctx, 19); err != nil {
		t.Fatal(err)
	}

	knownID, unknownID := insertLocalityListing(t, d, 1, "Wedding"), insertLocalityListing(t, d, 2, "")
	if _, err := provider.UpTo(d.ctx, 20); err != nil {
		t.Fatal(err)
	}

	for id, want := range map[string]string{knownID: "{Wedding}", unknownID: "{}"} {
		var localities string
		if err := d.db.QueryRowContext(d.ctx, "SELECT localities::text FROM listings WHERE id=$1", id).Scan(&localities); err != nil || localities != want {
			t.Fatal("migration changed the listing locality", localities, want, err)
		}
	}

	d.exec(t, "UPDATE listings SET localities=ARRAY['Mitte','Wedding'] WHERE id=$1", knownID)
	d.reject(t, "23502", "UPDATE listings SET localities=NULL WHERE id=$1", knownID)
	if _, err := provider.Down(d.ctx); err != nil {
		t.Fatal(err)
	}

	for id, want := range map[string]string{knownID: "Mitte", unknownID: ""} {
		var locality string
		if err := d.db.QueryRowContext(d.ctx, "SELECT locality FROM listings WHERE id=$1", id).Scan(&locality); err != nil || locality != want {
			t.Fatal("rollback did not keep the first locality", locality, want, err)
		}
	}
}

func insertLocalityListing(t *testing.T, d *testDatabase, number int, locality string) string {
	t.Helper()
	messageID, listingID := uuid.NewString(), uuid.NewString()
	d.exec(t, `INSERT INTO source_messages (id, account_id, source, message_id, sent_at, text, payload)
		VALUES ($1, 7, 'user:42', $2, now(), 'Original source', '{}')`, messageID, number)
	d.exec(t, `INSERT INTO listings (id, source_message_id, rental_period, rooms, price_eur, address, url, external_id, paywall, locality)
		VALUES ($1, $2, 'long', 2, 950, 'Berlin', 'https://example.com/1', $3, false, $4)`, listingID, messageID, strconv.Itoa(number), locality)
	return listingID
}

func TestSourceKeysMigration(t *testing.T) {
	d := newTestDatabase(t)
	provider := d.provider(t)
	if _, err := provider.UpTo(d.ctx, 20); err != nil {
		t.Fatal(err)
	}

	d.reject(t, "23514", `INSERT INTO source_cursors (id, account_id, source, message_id) VALUES (gen_random_uuid(), 0, 'stadtundland', 0)`)
	if _, err := provider.UpTo(d.ctx, 21); err != nil {
		t.Fatal(err)
	}

	d.exec(t, `INSERT INTO source_cursors (id, account_id, source, message_id) VALUES (gen_random_uuid(), 0, 'stadtundland', 1)`)
	d.exec(t, `INSERT INTO source_messages (id, account_id, source, message_id, sent_at, text, payload, external_key)
		VALUES (gen_random_uuid(), 0, 'stadtundland', 1, now(), '', '{}', '1050/8119/00207')`)
	d.exec(t, `INSERT INTO source_keys (id, account_id, source, external_key, first_seen_at, last_seen_at)
		VALUES (gen_random_uuid(), 0, 'stadtundland', '1050/8119/00207', now(), now())`)
	d.reject(t, "23505", `INSERT INTO source_keys (id, account_id, source, external_key, first_seen_at, last_seen_at)
		VALUES (gen_random_uuid(), 0, 'stadtundland', '1050/8119/00207', now(), now())`)
	d.reject(t, "23514", `INSERT INTO source_keys (id, account_id, source, external_key, first_seen_at, last_seen_at)
		VALUES (gen_random_uuid(), 0, 'stadtundland', '', now(), now())`)
	d.reject(t, "23514", `INSERT INTO source_keys (id, account_id, source, external_key, first_seen_at, last_seen_at)
		VALUES (gen_random_uuid(), -1, 'stadtundland', 'x', now(), now())`)
	d.reject(t, "23514", `UPDATE source_keys SET last_seen_at = first_seen_at - interval '1 second'`)
	d.reject(t, "23514", `UPDATE source_messages SET external_key = ''`)

	if _, err := provider.Down(d.ctx); err == nil {
		t.Fatal("rollback dropped web source data")
	}

	d.exec(t, "DELETE FROM source_messages WHERE account_id = 0")
	d.exec(t, "DELETE FROM source_cursors WHERE account_id = 0")
	if _, err := provider.Down(d.ctx); err != nil {
		t.Fatal(err)
	}
}
