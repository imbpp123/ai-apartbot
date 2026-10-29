package repository

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"apartbot/internal/domain"
)

type rowDatabase interface {
	Exec(context.Context, string, ...any) (pgconn.CommandTag, error)
	QueryRow(context.Context, string, ...any) pgx.Row
}

type PostgresUserRepository struct {
	db rowDatabase
}

func NewPostgresUserRepository(db rowDatabase) *PostgresUserRepository {
	return &PostgresUserRepository{db: db}
}

func (r *PostgresUserRepository) Create(ctx context.Context, user domain.User) error {
	_, err := r.db.Exec(ctx, `INSERT INTO users (id, telegram_id) VALUES ($1, NULLIF($2, ''))`, user.ID.String(), user.TelegramID)
	if err != nil {
		return fmt.Errorf("create user: %w", err)
	}

	return nil
}

func (r *PostgresUserRepository) Get(ctx context.Context, id uuid.UUID) (domain.User, error) {
	var user domain.User
	err := r.db.QueryRow(ctx, `SELECT id, COALESCE(telegram_id, '') FROM users WHERE id = $1`, id.String()).Scan(&user.ID, &user.TelegramID)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.User{}, fmt.Errorf("get user %s: %w", id, domain.ErrUserNotFound)
	}
	if err != nil {
		return domain.User{}, fmt.Errorf("get user %s: %w", id, err)
	}

	return user, nil
}
