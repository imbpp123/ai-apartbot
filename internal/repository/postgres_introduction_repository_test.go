package repository

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"apartbot/internal/domain"
)

func TestPostgresIntroductionRepository(t *testing.T) {
	text := "Hello'; DROP TABLE introductions; --\n\nStart here."
	db := &databaseStub{row: rowStub{values: []any{testUserID, "en", "v1", text}}}
	repo := NewPostgresIntroductionRepository(db)
	got, err := repo.Read(t.Context(), "en", "v1")
	if err != nil || got.ID != testUserID || got.Content != text {
		t.Fatal("introduction read failed", got, err)
	}
	if err := repo.Save(t.Context(), domain.Introduction{ID: testUserID, Language: "en", Version: "v1", Content: text}); err != nil {
		t.Fatal(err)
	}
	for i, want := range [][]any{{"en", "v1"}, {"en", "v1", text, testUserID.String()}} {
		call := db.calls[i]
		if call.ctx != t.Context() || !reflect.DeepEqual(call.args, want) || strings.Contains(call.query, text) {
			t.Fatal("introduction query lost parameters or context", call)
		}
	}
}

func TestPostgresIntroductionErrors(t *testing.T) {
	for _, failure := range []error{pgx.ErrNoRows, fmt.Errorf("scan: %w", pgx.ErrNoRows), context.Canceled, errors.New("database failed")} {
		db := &databaseStub{row: rowStub{err: failure}, err: failure}
		repo := NewPostgresIntroductionRepository(db)
		text, err := repo.Read(t.Context(), "en", "v1")
		if errors.Is(failure, pgx.ErrNoRows) {
			if text != (domain.Introduction{}) || err != nil {
				t.Fatal("missing introduction was not a cache miss", text, err)
			}
		} else if text != (domain.Introduction{}) || !errors.Is(err, failure) {
			t.Fatal("introduction read error was lost", text, err)
		}
		if err := repo.Save(t.Context(), domain.Introduction{Language: "en", Version: "v1", Content: "Hello"}); !errors.Is(err, failure) {
			t.Fatal("introduction write error was lost", err)
		}
	}
}

func TestPostgresIntroductionPersistence(t *testing.T) {
	db := newPostgresTestDatabase(t)
	repo := NewPostgresIntroductionRepository(db.pool)
	if text, err := repo.Read(t.Context(), "ru", "v1"); err != nil || text != (domain.Introduction{}) {
		t.Fatal("new cache was not empty", text, err)
	}
	for _, language := range []string{"ru", "en"} {
		if err := repo.Save(t.Context(), domain.Introduction{Language: language, Version: "v1", Content: "Hello " + language}); err != nil {
			t.Fatal(err)
		}
	}
	before, err := repo.Read(t.Context(), "ru", "v1")
	if err != nil || before.ID == uuid.Nil {
		t.Fatal("missing introduction ID", err)
	}
	if err := repo.Save(t.Context(), domain.Introduction{Language: "ru", Version: "v2", Content: "Привет!\n\nНачнём."}); err != nil {
		t.Fatal(err)
	}
	after, err := repo.Read(t.Context(), "ru", "v2")
	if err != nil || after.ID != before.ID {
		t.Fatal("introduction ID changed", err)
	}
	fresh := NewPostgresIntroductionRepository(db.pool)
	for _, tc := range []struct{ language, version, want string }{
		{"ru", "v1", ""}, {"ru", "v2", "Привет!\n\nНачнём."}, {"en", "v1", "Hello en"}, {"de", "v2", ""},
	} {
		if text, err := fresh.Read(t.Context(), tc.language, tc.version); err != nil || text.Content != tc.want {
			t.Fatal("cache persistence or isolation failed", tc, text, err)
		}
	}
	var count int
	if err := db.pool.QueryRow(t.Context(), "SELECT count(*) FROM introductions").Scan(&count); err != nil || count != 2 {
		t.Fatal("cache did not keep one row per language", count, err)
	}
}
