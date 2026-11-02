package migrations

import (
	"testing"

	"github.com/google/uuid"
)

func TestApplicationListingIDsMigration(t *testing.T) {
	d := newTestDatabase(t)
	provider := d.provider(t)
	if _, err := provider.UpTo(d.ctx, 9); err != nil {
		t.Fatal(err)
	}
	messageID := uuid.New()
	d.exec(t, `INSERT INTO source_messages (id, account_id, source, message_id, sent_at, text, payload)
		VALUES ($1, 7, 'user:42', 1, now(), 'Raw', '{}')`, messageID)
	d.exec(t, `INSERT INTO listing_parse_results (source_message_id, parser, version, status)
		VALUES ($1, 'berlinflatsbot', '1', 'parsed')`, messageID)
	d.exec(t, `INSERT INTO listings (source_message_id, rental_period, rooms, price_eur, address, url, external_id, paywall)
		VALUES ($1, 'long', 3.5, 1200, 'Berlin', 'https://example.com', '123', false)`, messageID)
	var resultID, listingID uuid.UUID
	if err := d.db.QueryRowContext(d.ctx, `SELECT p.id, l.id FROM listing_parse_results p
		JOIN listings l USING (source_message_id) WHERE p.source_message_id = $1`, messageID).Scan(&resultID, &listingID); err != nil {
		t.Fatal(err)
	}
	for _, phase := range []string{"up", "down", "up"} {
		if phase == "down" {
			if _, err := provider.Down(d.ctx); err != nil {
				t.Fatal(err)
			}
		} else if _, err := provider.UpTo(d.ctx, 10); err != nil {
			t.Fatal(err)
		}
		var gotResultID, gotListingID uuid.UUID
		if err := d.db.QueryRowContext(d.ctx, `SELECT p.id, l.id FROM listing_parse_results p
			JOIN listings l USING (source_message_id) WHERE p.source_message_id = $1`, messageID).Scan(&gotResultID, &gotListingID); err != nil || gotResultID != resultID || gotListingID != listingID {
			t.Fatal("migration changed existing IDs", phase, err)
		}
		for _, table := range []string{"listings", "listing_parse_results"} {
			var hasDefault bool
			if err := d.db.QueryRowContext(d.ctx, `SELECT column_default IS NOT NULL FROM information_schema.columns
				WHERE table_schema = current_schema() AND table_name = $1 AND column_name = 'id'`, table).Scan(&hasDefault); err != nil || hasDefault != (phase == "down") {
				t.Fatal("wrong ID default after migration", phase, table, err)
			}
		}
		if phase != "down" {
			d.reject(t, "23502", `INSERT INTO listing_parse_results (source_message_id, parser, version, status)
				VALUES ($1, 'berlinflatsbot', '1', 'parsed')`, messageID)
			d.reject(t, "23502", `INSERT INTO listings (source_message_id, rental_period, rooms, price_eur, address, url, external_id, paywall)
				VALUES ($1, 'long', 2, 900, 'Berlin', 'https://example.com', '456', false)`, messageID)
		}
	}
}
