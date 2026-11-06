package repository

import (
	"apartbot/internal/domain"
	"github.com/google/uuid"
	"testing"
)

func TestTranslationPersistenceAndConflict(t *testing.T) {
	db := newPostgresTestDatabase(t)
	repo := NewPostgresTranslationRepository(db.pool)
	row := domain.Translation{ID: uuid.New(), Language: "fr", Version: "v1", Texts: map[string]string{"title": "Annonce"}}
	saved, err := repo.Save(t.Context(), row)
	if err != nil || saved.ID != row.ID {
		t.Fatal(saved, err)
	}
	row.ID = uuid.New()
	row.Texts["title"] = "Changed"
	winner, err := repo.Save(t.Context(), row)
	if err != nil || winner.ID != saved.ID || winner.Texts["title"] != "Annonce" {
		t.Fatal(winner, err)
	}
	rows, err := NewPostgresTranslationRepository(db.pool).List(t.Context(), "v1")
	if err != nil || len(rows) != 1 || rows[0].ID != saved.ID {
		t.Fatal(rows, err)
	}
	missing, err := repo.Read(t.Context(), "fr", "v2")
	if err != nil || missing.ID != uuid.Nil {
		t.Fatal(missing, err)
	}
	row.ID = uuid.Nil
	if _, err := repo.Save(t.Context(), row); err == nil {
		t.Fatal("missing ID accepted")
	}
}
