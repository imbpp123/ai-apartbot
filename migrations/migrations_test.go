package migrations

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"
	"github.com/pressly/goose/v3/lock"
)

func TestNewProviderRejectsNilDatabase(t *testing.T) {
	if _, err := NewProvider(nil); err == nil {
		t.Fatal("nil database accepted")
	}
}

type testDatabase struct {
	db  *sql.DB
	ctx context.Context
}

func newTestDatabase(t *testing.T) *testDatabase {
	t.Helper()
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("set TEST_DATABASE_URL to run PostgreSQL migration tests")
	}

	config, err := pgx.ParseConfig(url)
	if err != nil {
		t.Fatal("invalid TEST_DATABASE_URL")
	}

	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	t.Cleanup(cancel)
	admin := stdlib.OpenDB(*config)
	t.Cleanup(func() { _ = admin.Close() })
	if err := admin.PingContext(ctx); err != nil {
		t.Fatal("cannot connect to test PostgreSQL")
	}

	schema := "migration_test_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	if _, err := admin.ExecContext(ctx, "CREATE SCHEMA "+schema); err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cleanupCancel()
		if _, err := admin.ExecContext(cleanupCtx, "DROP SCHEMA "+schema+" CASCADE"); err != nil {
			t.Error(err)
		}
	})
	config.RuntimeParams["search_path"] = schema
	db := stdlib.OpenDB(*config)
	t.Cleanup(func() { _ = db.Close() })
	return &testDatabase{db: db, ctx: ctx}
}

func (d *testDatabase) exec(t *testing.T, query string, args ...any) {
	t.Helper()
	if _, err := d.db.ExecContext(d.ctx, query, args...); err != nil {
		t.Fatal(err)
	}
}

func (d *testDatabase) reject(t *testing.T, code, query string, args ...any) {
	t.Helper()
	_, err := d.db.ExecContext(d.ctx, query, args...)
	var databaseError *pgconn.PgError
	if !errors.As(err, &databaseError) || databaseError.Code != code {
		t.Fatalf("want PostgreSQL error %s, got %v", code, err)
	}
}

func (d *testDatabase) provider(t *testing.T) *goose.Provider {
	t.Helper()
	provider, err := NewProvider(d.db)
	if err != nil {
		t.Fatal(err)
	}

	return provider
}

func TestPostgresMigrationLifecycle(t *testing.T) {
	versions := []int64{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 17, 18, 19, 20, 21, 22, 23, 24}
	d := newTestDatabase(t)
	provider := d.provider(t)
	results, err := provider.Up(d.ctx)
	if err != nil || len(results) != len(versions) {
		t.Fatalf("apply migrations: results %v, error %v", results, err)
	}

	userID := uuid.NewString()
	d.exec(t, "INSERT INTO users (id, telegram_id) VALUES ($1, $2)", userID, "12345678901234567890")
	d.exec(t, "INSERT INTO filters (id, user_id, state) VALUES (gen_random_uuid(), $1, 'editable'), (gen_random_uuid(), $1, 'active')", userID)
	d.exec(t, "INSERT INTO messages (user_id, role, content) VALUES ($1, 'user', 'Hello'), ($1, 'agent', 'Hi')", userID)

	if results, err := d.provider(t).Up(d.ctx); err != nil || len(results) != 0 {
		t.Fatalf("repeated up must do nothing: results %v, error %v", results, err)
	}

	var telegramID string
	if err := d.db.QueryRowContext(d.ctx, "SELECT telegram_id FROM users WHERE id = $1", userID).Scan(&telegramID); err != nil || telegramID != "12345678901234567890" {
		t.Fatalf("Telegram ID was changed: %q, error %v", telegramID, err)
	}

	statuses, err := provider.Status(d.ctx)
	if err != nil || len(statuses) != len(versions) {
		t.Fatalf("status: %v, error %v", statuses, err)
	}

	for i, status := range statuses {
		if status.State != goose.StateApplied || status.Source.Version != versions[i] {
			t.Fatalf("unexpected migration status: %+v", status)
		}
	}

	for i := len(versions) - 1; i >= 0; i-- {
		version := versions[i]
		result, err := provider.Down(d.ctx)
		if err != nil || result.Source.Version != version {
			t.Fatalf("rollback %d: result %v, error %v", version, result, err)
		}
	}

	for _, table := range []string{"users", "filters", "messages", "introductions", "source_messages", "source_cursors", "listings", "listing_parse_results", "listing_notifications", "translations", "source_keys", "ai_daily_usage", "ai_user_daily_usage"} {
		var exists bool
		if err := d.db.QueryRowContext(d.ctx, "SELECT to_regclass($1) IS NOT NULL", table).Scan(&exists); err != nil || exists {
			t.Fatalf("table %s remains after rollback: %v", table, err)
		}
	}

	if _, err := provider.Down(d.ctx); !errors.Is(err, goose.ErrNoNextVersion) {
		t.Fatalf("unexpected empty rollback error: %v", err)
	}

	if results, err := provider.Up(d.ctx); err != nil || len(results) != len(versions) {
		t.Fatalf("apply after rollback: results %v, error %v", results, err)
	}
}

func TestExactRoomsRollbackPreservesSavedFilter(t *testing.T) {
	d := newTestDatabase(t)
	provider := d.provider(t)
	if _, err := provider.UpTo(d.ctx, 19); err != nil {
		t.Fatal(err)
	}

	userID := uuid.New()
	d.exec(t, "INSERT INTO users (id) VALUES ($1)", userID)
	d.exec(t, "INSERT INTO filters (id, user_id, state, rooms_exact) VALUES ($1, $2, 'active', 2.5)", uuid.New(), userID)
	d.reject(t, "23514", "UPDATE filters SET rooms_min = 2")
	d.reject(t, "23514", "UPDATE filters SET rooms_max = 3")
	d.reject(t, "23514", "UPDATE filters SET rooms_exact = 0")

	if _, err := provider.Down(d.ctx); err == nil {
		t.Fatal("rollback removed a saved exact count")
	}

	var exact float64
	if err := d.db.QueryRowContext(d.ctx, "SELECT rooms_exact FROM filters WHERE user_id = $1", userID).Scan(&exact); err != nil || exact != 2.5 {
		t.Fatal("rollback changed the saved filter", exact, err)
	}

	d.exec(t, "UPDATE filters SET rooms_exact = NULL, rooms_min = 2")
	if _, err := provider.Down(d.ctx); err != nil {
		t.Fatal(err)
	}
}

func TestPostgresSchemaConstraints(t *testing.T) {
	d := newTestDatabase(t)
	if _, err := d.provider(t).Up(d.ctx); err != nil {
		t.Fatal(err)
	}

	userID := uuid.NewString()
	otherID := uuid.NewString()
	d.exec(t, "INSERT INTO users (id, telegram_id) VALUES ($1, '123456')", userID)
	d.exec(t, "INSERT INTO users (id) VALUES ($1), ($2)", otherID, uuid.NewString())
	d.exec(t, "INSERT INTO users (id, telegram_id) VALUES ($1, NULL), ($2, NULL)", uuid.NewString(), uuid.NewString())
	d.exec(t, "INSERT INTO users (id, telegram_id) VALUES ($1, ''), ($2, '')", uuid.NewString(), uuid.NewString())
	d.reject(t, "23505", "INSERT INTO users (id) VALUES ($1)", userID)
	d.reject(t, "23505", "INSERT INTO users (id, telegram_id) VALUES ($1, '123456')", uuid.NewString())

	for _, tc := range []struct {
		name   string
		fields string
		values string
	}{
		{"empty filter", "", ""},
		{"full filter", ", rental_period, rooms_min, rooms_max, price_min, price_max, space_min, space_max, location", ", 'long', 1, 3, 0, 1500, 20, 80, ARRAY['Mitte', 'Pankow']"},
		{"lower bounds", ", rooms_min, price_min, space_min", ", 1, 0, 1"},
		{"upper bounds", ", rooms_max, price_max, space_max", ", 2, 1000, 50"},
		{"equal bounds", ", rooms_min, rooms_max, price_min, price_max, space_min, space_max", ", 2, 2, 0, 0, 1, 1"},
		{"exact count", ", rooms_exact", ", 2.5"},
		{"short rental", ", rental_period", ", 'short'"},
		{"new rental period", ", rental_period", ", 'other'"},
		{"new location", ", location", ", ARRAY['New location']"},
		{"empty location", ", location", ", ARRAY[]::TEXT[]"},
		{"null location entry", ", location", ", ARRAY['Mitte', NULL]"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			query := "INSERT INTO filters (id, user_id, state" + tc.fields + ") VALUES (gen_random_uuid(), $1, 'editable'" + tc.values + ")"
			d.exec(t, query, userID)
			d.exec(t, "DELETE FROM filters WHERE user_id = $1", userID)
		})
	}

	for _, field := range []string{"rooms", "price", "space"} {
		t.Run(field, func(t *testing.T) {
			for _, bound := range []string{"min", "max"} {
				minimum := "0"
				if field == "price" {
					minimum = "-1"
				}

				d.reject(t, "23514", fmt.Sprintf("INSERT INTO filters (id, user_id, state, %s_%s) VALUES (gen_random_uuid(), $1, 'editable', %s)", field, bound, minimum), userID)
			}

			d.reject(t, "23514", fmt.Sprintf("INSERT INTO filters (id, user_id, state, %s_min, %s_max) VALUES (gen_random_uuid(), $1, 'editable', 3, 2)", field, field), userID)
		})
	}

	filterID := uuid.NewString()
	d.exec(t, "INSERT INTO filters (id, user_id, state) VALUES ($1, $2, 'editable'), (gen_random_uuid(), $2, 'active'), (gen_random_uuid(), $3, 'editable')", filterID, userID, otherID)
	d.reject(t, "23505", "INSERT INTO filters (id, user_id, state) VALUES (gen_random_uuid(), $1, 'editable')", userID)
	d.reject(t, "23505", "INSERT INTO filters (id, user_id, state) VALUES ($1, $2, 'active')", filterID, otherID)
	d.reject(t, "23502", "INSERT INTO filters (user_id, state) VALUES ($1, 'other')", userID)
	d.reject(t, "23502", "INSERT INTO filters (id, user_id, state) VALUES (gen_random_uuid(), NULL, 'editable')")
	d.reject(t, "23502", "INSERT INTO filters (id, user_id, state) VALUES (gen_random_uuid(), $1, NULL)", userID)
	d.exec(t, "INSERT INTO filters (id, user_id, state) VALUES (gen_random_uuid(), $1, 'other')", userID)
	d.reject(t, "23503", "INSERT INTO filters (id, user_id, state) VALUES (gen_random_uuid(), $1, 'editable')", uuid.NewString())
	d.reject(t, "23503", "INSERT INTO messages (user_id, role, content) VALUES ($1, 'user', 'Hello')", uuid.NewString())
	d.exec(t, "INSERT INTO messages (user_id, role, content) VALUES ($1, 'system', 'Hello')", userID)
	d.exec(t, "DELETE FROM messages WHERE user_id = $1", userID)
	d.reject(t, "23502", "INSERT INTO messages (user_id, role, content) VALUES ($1, NULL, 'Hello')", userID)
	for _, content := range []string{"", "   ", "\t\r\n"} {
		d.reject(t, "23514", "INSERT INTO messages (user_id, role, content) VALUES ($1, 'user', $2)", userID, content)
	}

	d.exec(t, "INSERT INTO messages (user_id, role, content) VALUES ($1, 'user', 'Hello'), ($2, 'user', 'Other'), ($1, 'agent', 'Hi')", userID, otherID)
	rows, err := d.db.QueryContext(d.ctx, "SELECT role, content FROM messages WHERE user_id = $1 ORDER BY sequence", userID)
	if err != nil {
		t.Fatal(err)
	}

	defer func() { _ = rows.Close() }()
	var history []string
	for rows.Next() {
		var role, content string
		if err := rows.Scan(&role, &content); err != nil {
			t.Fatal(err)
		}

		history = append(history, role+":"+content)
	}

	if err := rows.Err(); err != nil || strings.Join(history, ",") != "user:Hello,agent:Hi" {
		t.Fatalf("history order or ownership failed: %v, error %v", history, err)
	}

	d.exec(t, "DELETE FROM users WHERE id = $1", userID)
	for _, table := range []string{"filters", "messages"} {
		var deleted, remaining int
		query := "SELECT count(*) FILTER (WHERE user_id = $1), count(*) FILTER (WHERE user_id = $2) FROM " + table
		if err := d.db.QueryRowContext(d.ctx, query, userID, otherID).Scan(&deleted, &remaining); err != nil || deleted != 0 || remaining != 1 {
			t.Fatalf("cascade for %s: deleted %d, remaining %d, error %v", table, deleted, remaining, err)
		}
	}
}

func TestPostgresMigrationLock(t *testing.T) {
	d := newTestDatabase(t)
	conn, err := d.db.Conn(d.ctx)
	if err != nil {
		t.Fatal(err)
	}

	defer func() { _ = conn.Close() }()
	if _, err := conn.ExecContext(d.ctx, "SELECT pg_advisory_lock($1)", lock.DefaultLockID); err != nil {
		t.Fatal(err)
	}

	defer func() {
		cleanupCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if _, err := conn.ExecContext(cleanupCtx, "SELECT pg_advisory_unlock($1)", lock.DefaultLockID); err != nil {
			t.Error(err)
		}
	}()
	ctx, cancel := context.WithTimeout(d.ctx, 100*time.Millisecond)
	defer cancel()
	if _, err := d.provider(t).Up(ctx); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("migration did not wait for the advisory lock: %v", err)
	}

	var exists bool
	if err := d.db.QueryRowContext(d.ctx, "SELECT to_regclass('users') IS NOT NULL").Scan(&exists); err != nil || exists {
		t.Fatalf("blocked migration changed the schema: exists %v, error %v", exists, err)
	}
}

func TestTelegramChatMigrationPreservesUsers(t *testing.T) {
	d := newTestDatabase(t)
	provider := d.provider(t)
	if _, err := provider.UpTo(d.ctx, 3); err != nil {
		t.Fatal(err)
	}
	id := uuid.NewString()
	d.exec(t, "INSERT INTO users (id, telegram_id) VALUES ($1, '42')", id)
	d.exec(t, "INSERT INTO messages (user_id, role, content) VALUES ($1, 'user', 'Saved')", id)
	if _, err := provider.UpTo(d.ctx, 4); err != nil {
		t.Fatal(err)
	}

	var chatID *int64
	var telegramID string
	if err := d.db.QueryRowContext(d.ctx, "SELECT telegram_id, telegram_chat_id FROM users WHERE id = $1", id).Scan(&telegramID, &chatID); err != nil || telegramID != "42" || chatID != nil {
		t.Fatal("migration changed the old user", telegramID, chatID, err)
	}
	d.exec(t, "UPDATE users SET telegram_chat_id = 42 WHERE id = $1", id)
	if _, err := provider.Down(d.ctx); err != nil {
		t.Fatal(err)
	}
	var count int
	if err := d.db.QueryRowContext(d.ctx, "SELECT count(*) FROM messages WHERE user_id = $1", id).Scan(&count); err != nil || count != 1 {
		t.Fatal("rollback removed user history", count, err)
	}
}

func TestDropTelegramChatIDPreservesData(t *testing.T) {
	d := newTestDatabase(t)
	provider := d.provider(t)
	if _, err := provider.UpTo(d.ctx, 4); err != nil {
		t.Fatal(err)
	}
	userID := uuid.NewString()
	d.exec(t, "INSERT INTO users (id, telegram_id, telegram_chat_id) VALUES ($1, '42', 42)", userID)
	d.exec(t, "INSERT INTO users (id) VALUES ($1)", uuid.NewString())
	d.exec(t, "INSERT INTO users (id, telegram_id) VALUES ($1, '12345678901234567890')", uuid.NewString())
	d.exec(t, "INSERT INTO filters (id, user_id, state, price_max) VALUES (gen_random_uuid(), $1, 'editable', 900)", userID)
	d.exec(t, "INSERT INTO messages (user_id, role, content) VALUES ($1, 'user', 'Saved')", userID)

	for _, phase := range []string{"up", "down", "up"} {
		if phase == "down" {
			if _, err := provider.Down(d.ctx); err != nil {
				t.Fatal(err)
			}
		} else if _, err := provider.UpTo(d.ctx, 5); err != nil {
			t.Fatal(err)
		}

		var exists bool
		if err := d.db.QueryRowContext(d.ctx, `SELECT EXISTS (
			SELECT 1 FROM information_schema.columns
			WHERE table_schema = current_schema() AND table_name = 'users' AND column_name = 'telegram_chat_id'
		)`).Scan(&exists); err != nil || exists != (phase == "down") {
			t.Fatal("wrong Telegram schema after migration", phase, exists, err)
		}

		var telegramID, content string
		var price, count int
		if err := d.db.QueryRowContext(d.ctx, `
			SELECT users.telegram_id, filters.price_max, messages.content
			FROM users JOIN filters ON filters.user_id = users.id JOIN messages ON messages.user_id = users.id
			WHERE users.id = $1`, userID).Scan(&telegramID, &price, &content); err != nil || telegramID != "42" || price != 900 || content != "Saved" {
			t.Fatal("migration changed user data", phase, telegramID, price, content, err)
		}
		if err := d.db.QueryRowContext(d.ctx, "SELECT count(*) FROM users").Scan(&count); err != nil || count != 3 {
			t.Fatal("migration removed users", phase, count, err)
		}
	}
}

func TestIntroductionSchemaConstraints(t *testing.T) {
	d := newTestDatabase(t)
	if _, err := d.provider(t).Up(d.ctx); err != nil {
		t.Fatal(err)
	}
	d.exec(t, "INSERT INTO introductions (language, version, content) VALUES ('ru', 'v1', 'Привет!')")
	d.reject(t, "23505", "INSERT INTO introductions (language, version, content) VALUES ('ru', 'v2', 'Hello')")
	for _, tc := range []struct{ language, version, content any }{
		{nil, "v1", "Hello"}, {"en", nil, "Hello"}, {"en", "v1", nil},
	} {
		d.reject(t, "23502", "INSERT INTO introductions (language, version, content) VALUES ($1, $2, $3)", tc.language, tc.version, tc.content)
	}
	for _, tc := range []struct{ language, version, content string }{
		{"", "v1", "Hello"}, {"  ", "v1", "Hello"}, {"en", "", "Hello"}, {"en", "v1", " \t\n"},
	} {
		d.reject(t, "23514", "INSERT INTO introductions (language, version, content) VALUES ($1, $2, $3)", tc.language, tc.version, tc.content)
	}
}
