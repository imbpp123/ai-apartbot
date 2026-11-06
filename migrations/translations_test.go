package migrations

import (
	"github.com/google/uuid"
	"testing"
)

func TestTranslationsMigrationAndRollback(t *testing.T) {
	d := newTestDatabase(t)
	provider := d.provider(t)
	if _, err := provider.UpTo(d.ctx, 17); err != nil {
		t.Fatal(err)
	}
	user, filter := uuid.NewString(), uuid.NewString()
	d.exec(t, "INSERT INTO users (id, telegram_id) VALUES ($1,'42')", user)
	d.exec(t, "INSERT INTO filters (id,user_id,state) VALUES ($1,$2,'active')", filter, user)
	if _, err := provider.UpTo(d.ctx, 18); err != nil {
		t.Fatal(err)
	}
	d.exec(t, "UPDATE filters SET notification_language='fr' WHERE id=$1", filter)
	d.reject(t, "23514", "UPDATE filters SET notification_language='bad_tag' WHERE id=$1", filter)
	d.exec(t, `INSERT INTO translations (id,language,version,texts) VALUES ($1,'fr','v1','{}')`, uuid.NewString())
	if _, err := provider.Down(d.ctx); err != nil {
		t.Fatal(err)
	}
	var language string
	if err := d.db.QueryRowContext(d.ctx, "SELECT notification_language FROM filters WHERE id=$1", filter).Scan(&language); err != nil || language != "en" {
		t.Fatal(language, err)
	}
}
