package repository

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"apartbot/internal/domain"
)

type userDatabase interface {
	Exec(context.Context, string, ...any) (pgconn.CommandTag, error)
	QueryRow(context.Context, string, ...any) pgx.Row
}

type PostgresUserRepository struct {
	db userDatabase
}

func NewPostgresUserRepository(db userDatabase) *PostgresUserRepository {
	return &PostgresUserRepository{db: db}
}

func (r *PostgresUserRepository) GetByTelegramID(ctx context.Context, telegramID string) (domain.User, error) {
	var user domain.User
	err := r.db.QueryRow(ctx, `SELECT id, telegram_id FROM users WHERE telegram_id = $1 AND telegram_id <> ''`, telegramID).Scan(&user.ID, &user.TelegramID)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.User{}, domain.ErrUserNotFound
	}
	if err != nil {
		return domain.User{}, fmt.Errorf("get Telegram user: %w", err)
	}

	return user, nil
}

func (r *PostgresUserRepository) RegisterTelegram(ctx context.Context, candidate domain.User) (domain.User, error) {
	var user domain.User
	err := r.db.QueryRow(ctx, `
		INSERT INTO users (id, telegram_id) VALUES ($1, $2)
		ON CONFLICT (telegram_id) WHERE telegram_id IS NOT NULL AND telegram_id <> ''
		DO UPDATE SET telegram_id = EXCLUDED.telegram_id, telegram_delivery_blocked = false,
		telegram_delivery_epoch = users.telegram_delivery_epoch + 1
		RETURNING id, telegram_id`, candidate.ID.String(), candidate.TelegramID).Scan(&user.ID, &user.TelegramID)
	if err != nil {
		return domain.User{}, fmt.Errorf("register Telegram user: %w", err)
	}

	return user, nil
}

// UnblockTelegram allows delivery again. It always starts a new epoch, so an
// older send that fails later cannot block the user again.
func (r *PostgresUserRepository) UnblockTelegram(ctx context.Context, telegramID string) error {
	_, err := r.db.Exec(ctx, `UPDATE users SET telegram_delivery_blocked = false, telegram_delivery_epoch = telegram_delivery_epoch + 1
		WHERE telegram_id = $1`, telegramID)
	if err != nil {
		return fmt.Errorf("unblock Telegram user: %w", err)
	}

	return nil
}
