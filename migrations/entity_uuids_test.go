package migrations

import (
	"testing"

	"github.com/google/uuid"
)

func TestEntityUUIDMigrationPreservesData(t *testing.T) {
	d := newTestDatabase(t)
	provider := d.provider(t)
	if _, err := provider.UpTo(d.ctx, 7); err != nil {
		t.Fatal(err)
	}
	userID, filterID := uuid.New(), uuid.New()
	d.exec(t, "INSERT INTO users (id, telegram_id) VALUES ($1, '42')", userID)
	d.exec(t, "INSERT INTO filters (id, user_id, state, price_max) VALUES ($1, $2, 'editable', 900)", filterID, userID)
	d.exec(t, "INSERT INTO messages (user_id, role, content) VALUES ($1, 'user', 'First'), ($1, 'agent', 'Second')", userID)
	d.exec(t, "INSERT INTO introductions (language, version, content) VALUES ('en', 'v1', 'Hello')")
	d.exec(t, "INSERT INTO source_cursors (account_id, source, message_id) VALUES (7, 'user:42', 18)")
	d.exec(t, "INSERT INTO source_messages (account_id, source, message_id, sent_at, text, payload) VALUES (7, 'user:42', 18, now(), 'Apartment', '{\"url\":\"https://example.com\"}')")

	for _, phase := range []string{"up", "down", "up"} {
		if phase == "down" {
			if _, err := provider.Down(d.ctx); err != nil {
				t.Fatal(err)
			}
		} else if _, err := provider.UpTo(d.ctx, 8); err != nil {
			t.Fatal(err)
		}

		var gotUserID, gotFilterID uuid.UUID
		var price, cursor int
		var content, url string
		if err := d.db.QueryRowContext(d.ctx, "SELECT users.id, filters.id, filters.price_max FROM users JOIN filters ON filters.user_id = users.id").Scan(&gotUserID, &gotFilterID, &price); err != nil || gotUserID != userID || gotFilterID != filterID || price != 900 {
			t.Fatal("migration changed existing IDs or filters", phase, err)
		}
		if err := d.db.QueryRowContext(d.ctx, "SELECT content FROM introductions WHERE language = 'en'").Scan(&content); err != nil || content != "Hello" {
			t.Fatal("migration changed introduction", phase, err)
		}
		if err := d.db.QueryRowContext(d.ctx, "SELECT message_id FROM source_cursors WHERE account_id = 7 AND source = 'user:42'").Scan(&cursor); err != nil || cursor != 18 {
			t.Fatal("migration changed cursor", phase, err)
		}
		if err := d.db.QueryRowContext(d.ctx, "SELECT payload->>'url' FROM source_messages WHERE account_id = 7 AND source = 'user:42' AND message_id = 18").Scan(&url); err != nil || url != "https://example.com" {
			t.Fatal("migration changed source payload", phase, err)
		}
		order := "sequence"
		if phase == "down" {
			order = "id"
		}
		var history string
		if err := d.db.QueryRowContext(d.ctx, "SELECT string_agg(content, ',' ORDER BY "+order+") FROM messages WHERE user_id = $1", userID).Scan(&history); err != nil || history != "First,Second" {
			t.Fatal("migration changed message order", phase, err)
		}
		if phase != "down" {
			for _, table := range []string{"users", "filters", "messages", "introductions", "source_cursors", "source_messages"} {
				var id uuid.UUID
				if err := d.db.QueryRowContext(d.ctx, "SELECT id FROM "+table+" LIMIT 1").Scan(&id); err != nil || id.Version() != 4 || id.Variant() != uuid.RFC4122 {
					t.Fatal("entity has no valid UUID", table, err)
				}
				var key string
				if err := d.db.QueryRowContext(d.ctx, `SELECT a.attname FROM pg_index i
					JOIN pg_attribute a ON a.attrelid = i.indrelid AND a.attnum = ANY(i.indkey)
					WHERE i.indrelid = $1::regclass AND i.indisprimary`, table).Scan(&key); err != nil || key != "id" {
					t.Fatal("UUID is not the primary key", table, key, err)
				}
			}
			d.reject(t, "23505", "INSERT INTO introductions (language, version, content) VALUES ('en', 'v2', 'Other')")
			d.reject(t, "23505", "INSERT INTO source_cursors (account_id, source, message_id) VALUES (7, 'user:42', 20)")
			d.reject(t, "23505", "INSERT INTO source_messages (account_id, source, message_id, sent_at, text, payload) VALUES (7, 'user:42', 18, now(), 'Other', '{}')")
		}
	}
}
