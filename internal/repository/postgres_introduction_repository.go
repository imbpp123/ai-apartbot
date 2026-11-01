package repository

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

type introductionDatabase interface {
	QueryRow(context.Context, string, ...any) pgx.Row
	Exec(context.Context, string, ...any) (pgconn.CommandTag, error)
}

type PostgresIntroductionRepository struct {
	db introductionDatabase
}

func NewPostgresIntroductionRepository(db introductionDatabase) *PostgresIntroductionRepository {
	return &PostgresIntroductionRepository{db: db}
}

func (r *PostgresIntroductionRepository) Read(ctx context.Context, language, version string) (string, error) {
	var text string
	err := r.db.QueryRow(ctx, `SELECT content FROM introductions WHERE language = $1 AND version = $2`, language, version).Scan(&text)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("read introduction: %w", err)
	}

	return text, nil
}

func (r *PostgresIntroductionRepository) Save(ctx context.Context, language, version, text string) error {
	_, err := r.db.Exec(ctx, `
		INSERT INTO introductions (language, version, content) VALUES ($1, $2, $3)
		ON CONFLICT (language) DO UPDATE SET version = EXCLUDED.version, content = EXCLUDED.content`, language, version, text)
	if err != nil {
		return fmt.Errorf("save introduction: %w", err)
	}

	return nil
}
