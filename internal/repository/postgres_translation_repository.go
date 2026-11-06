package repository

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"apartbot/internal/domain"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

type translationDatabase interface {
	rowDatabase
	Query(context.Context, string, ...any) (pgx.Rows, error)
}

type PostgresTranslationRepository struct{ db translationDatabase }

func NewPostgresTranslationRepository(db translationDatabase) *PostgresTranslationRepository {
	return &PostgresTranslationRepository{db: db}
}

func scanTranslation(row pgx.Row) (domain.Translation, error) {
	var result domain.Translation
	var raw []byte
	if err := row.Scan(&result.ID, &result.Language, &result.Version, &raw); err != nil {
		return result, err
	}
	if err := json.Unmarshal(raw, &result.Texts); err != nil {
		return domain.Translation{}, fmt.Errorf("decode translation: %w", err)
	}
	return result, nil
}

func (r *PostgresTranslationRepository) Read(ctx context.Context, language, version string) (domain.Translation, error) {
	row, err := scanTranslation(r.db.QueryRow(ctx, "SELECT id, language, version, texts FROM translations WHERE language = $1 AND version = $2", language, version))
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.Translation{}, nil
	}
	return row, err
}

func (r *PostgresTranslationRepository) List(ctx context.Context, version string) ([]domain.Translation, error) {
	rows, err := r.db.Query(ctx, "SELECT id, language, version, texts FROM translations WHERE version = $1", version)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var result []domain.Translation
	for rows.Next() {
		row, err := scanTranslation(rows)
		if err != nil {
			return nil, err
		}
		result = append(result, row)
	}
	return result, rows.Err()
}

func (r *PostgresTranslationRepository) Save(ctx context.Context, row domain.Translation) (domain.Translation, error) {
	if row.ID == uuid.Nil {
		return domain.Translation{}, fmt.Errorf("translation ID is required")
	}
	raw, err := json.Marshal(row.Texts)
	if err != nil {
		return domain.Translation{}, err
	}
	return scanTranslation(r.db.QueryRow(ctx, `INSERT INTO translations (id, language, version, texts) VALUES ($1, $2, $3, $4::jsonb)
 ON CONFLICT (language, version) DO UPDATE SET language = EXCLUDED.language
 RETURNING id, language, version, texts`, row.ID, row.Language, row.Version, raw))
}
