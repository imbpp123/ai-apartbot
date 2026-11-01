package repository

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"apartbot/internal/domain"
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

func (r *PostgresIntroductionRepository) Read(ctx context.Context, language, version string) (domain.Introduction, error) {
	var introduction domain.Introduction
	err := r.db.QueryRow(ctx, `SELECT id, language, version, content FROM introductions WHERE language = $1 AND version = $2`, language, version).Scan(&introduction.ID, &introduction.Language, &introduction.Version, &introduction.Content)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.Introduction{}, nil
	}
	if err != nil {
		return domain.Introduction{}, fmt.Errorf("read introduction: %w", err)
	}

	return introduction, nil
}

func (r *PostgresIntroductionRepository) Save(ctx context.Context, introduction domain.Introduction) error {
	_, err := r.db.Exec(ctx, `
		INSERT INTO introductions (language, version, content, id) VALUES ($1, $2, $3, COALESCE($4::uuid, gen_random_uuid()))
		ON CONFLICT (language) DO UPDATE SET version = EXCLUDED.version, content = EXCLUDED.content`, introduction.Language, introduction.Version, introduction.Content, nullableID(introduction.ID))
	if err != nil {
		return fmt.Errorf("save introduction: %w", err)
	}

	return nil
}
