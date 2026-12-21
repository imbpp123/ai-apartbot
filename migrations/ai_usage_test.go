package migrations

import (
	"testing"

	"github.com/google/uuid"
)

func TestAIUsageMigrationConstraintsAndRollback(t *testing.T) {
	d := newTestDatabase(t)
	provider := d.provider(t)
	if _, err := provider.UpTo(d.ctx, 22); err != nil {
		t.Fatal(err)
	}

	user := uuid.NewString()
	d.exec(t, "INSERT INTO users (id) VALUES ($1)", user)
	d.exec(t, "INSERT INTO ai_daily_usage (id, day) VALUES ($1, '2026-12-21')", uuid.NewString())
	d.reject(t, "23505", "INSERT INTO ai_daily_usage (id, day) VALUES ($1, '2026-12-21')", uuid.NewString())
	d.reject(t, "23514", "UPDATE ai_daily_usage SET turns = -1")
	d.exec(t, "INSERT INTO ai_user_daily_usage (id, user_id, day) VALUES ($1, $2, '2026-12-21')", uuid.NewString(), user)
	d.reject(t, "23505", "INSERT INTO ai_user_daily_usage (id, user_id, day) VALUES ($1, $2, '2026-12-21')", uuid.NewString(), user)
	d.reject(t, "23503", "INSERT INTO ai_user_daily_usage (id, user_id, day) VALUES ($1, $2, '2026-12-21')", uuid.NewString(), uuid.NewString())
	d.reject(t, "23514", "UPDATE ai_user_daily_usage SET turns = -1")
	d.exec(t, "DELETE FROM users WHERE id = $1", user)

	var rows int
	if err := d.db.QueryRowContext(d.ctx, "SELECT count(*) FROM ai_user_daily_usage").Scan(&rows); err != nil || rows != 0 {
		t.Fatal("user usage was not deleted with the user", rows, err)
	}

	if _, err := provider.Down(d.ctx); err != nil {
		t.Fatal(err)
	}
}
