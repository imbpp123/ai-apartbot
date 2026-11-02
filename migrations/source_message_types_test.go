package migrations

import (
	"testing"

	"github.com/google/uuid"
)

func TestSourceMessageTypesMigration(t *testing.T) {
	d := newTestDatabase(t)
	provider := d.provider(t)
	if _, err := provider.UpTo(d.ctx, 10); err != nil {
		t.Fatal(err)
	}
	listingMessageID, serviceMessageID := uuid.New(), uuid.New()
	listingID, resultID := uuid.New(), uuid.New()
	d.exec(t, `INSERT INTO source_messages (id, account_id, source, message_id, sent_at, text, payload)
		VALUES ($1, 7, 'user:42', 1, now(), 'Listing', '{}'), ($2, 7, 'user:42', 2, now(), 'Service', '{}')`, listingMessageID, serviceMessageID)
	d.exec(t, `INSERT INTO listings (id, source_message_id, rental_period, rooms, price_eur, address, url, external_id, paywall)
		VALUES ($1, $2, 'long', 3.5, 1200, 'Berlin', 'https://example.com', '123', false)`, listingID, listingMessageID)
	d.exec(t, `INSERT INTO listing_parse_results (id, source_message_id, parser, version, status, reason_code, reason)
		VALUES ($1, $2, 'berlinflatsbot', '1', 'review', 'unknown_format', 'unknown format')`, resultID, serviceMessageID)

	for _, phase := range []string{"up", "down", "up"} {
		if phase == "down" {
			if _, err := provider.Down(d.ctx); err != nil {
				t.Fatal(err)
			}
		} else if _, err := provider.UpTo(d.ctx, 11); err != nil {
			t.Fatal(err)
		}
		var gotListingID, gotResultID uuid.UUID
		var rooms float64
		if err := d.db.QueryRowContext(d.ctx, "SELECT id, rooms FROM listings WHERE source_message_id = $1", listingMessageID).Scan(&gotListingID, &rooms); err != nil || gotListingID != listingID || rooms != 3.5 {
			t.Fatal("migration changed the stored listing", phase, err)
		}
		var status string
		if err := d.db.QueryRowContext(d.ctx, "SELECT id, status FROM listing_parse_results WHERE source_message_id = $1", serviceMessageID).Scan(&gotResultID, &status); err != nil || gotResultID != resultID || status != "review" {
			t.Fatal("migration changed or lost the result", phase, status, err)
		}
		if phase == "down" {
			continue
		}
		var exchange bool
		if err := d.db.QueryRowContext(d.ctx, "SELECT exchange_required FROM listings WHERE source_message_id = $1", listingMessageID).Scan(&exchange); err != nil || exchange {
			t.Fatal("migration changed existing listings to exchanges", err)
		}
		d.exec(t, "UPDATE listing_parse_results SET status = 'ignored', reason_code = 'not_listing', reason = 'known service message' WHERE id = $1", resultID)
		d.reject(t, "23514", `INSERT INTO listing_parse_results (id, source_message_id, parser, version, status)
			VALUES ($1, $2, 'berlinflatsbot', '2', 'ignored')`, uuid.New(), listingMessageID)
	}
}
