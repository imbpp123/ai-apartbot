package repository

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"apartbot/internal/domain"
)

type sourceDatabase interface {
	QueryRow(context.Context, string, ...any) pgx.Row
	Exec(context.Context, string, ...any) (pgconn.CommandTag, error)
}

type PostgresSourceRepository struct {
	db sourceDatabase
}

func NewPostgresSourceRepository(db sourceDatabase) *PostgresSourceRepository {
	return &PostgresSourceRepository{db: db}
}

func (r *PostgresSourceRepository) ReadCursor(ctx context.Context, accountID int64, source string) (domain.SourceCursor, error) {
	cursor := domain.SourceCursor{AccountID: accountID, Source: source}
	err := r.db.QueryRow(ctx, `SELECT id, message_id FROM source_cursors WHERE account_id = $1 AND source = $2`, accountID, source).Scan(&cursor.ID, &cursor.MessageID)
	if errors.Is(err, pgx.ErrNoRows) {
		return cursor, nil
	}
	if err != nil {
		return domain.SourceCursor{}, fmt.Errorf("read source cursor: %w", err)
	}
	return cursor, nil
}

func (r *PostgresSourceRepository) SaveCursor(ctx context.Context, cursor domain.SourceCursor) error {
	_, err := r.db.Exec(ctx, `INSERT INTO source_cursors (account_id, source, message_id, id) VALUES ($1, $2, $3, $4)
		ON CONFLICT (account_id, source) DO UPDATE SET message_id = GREATEST(source_cursors.message_id, EXCLUDED.message_id)`, cursor.AccountID, cursor.Source, cursor.MessageID, newID(cursor.ID))
	if err != nil {
		return fmt.Errorf("save source cursor: %w", err)
	}
	return nil
}

func (r *PostgresSourceRepository) SaveMessage(ctx context.Context, message domain.SourceMessage) error {
	_, err := r.db.Exec(ctx, `INSERT INTO source_messages (account_id, source, message_id, sent_at, text, payload, id)
		VALUES ($1, $2, $3, $4, $5, $6::jsonb, $7) ON CONFLICT (account_id, source, message_id) DO NOTHING`,
		message.AccountID, message.Source, message.MessageID, message.SentAt, message.Text, string(message.Payload), newID(message.ID))
	if err != nil {
		return fmt.Errorf("save source message: %w", err)
	}
	return nil
}

// PruneExpired deletes messages older than one year together with their listings.
func (r *PostgresSourceRepository) PruneExpired(ctx context.Context, accountID int64, source string, now time.Time) error {
	_, err := r.db.Exec(ctx, `DELETE FROM source_messages WHERE account_id = $1 AND source = $2 AND sent_at < ($3::timestamptz - interval '1 year')`, accountID, source, now)
	if err != nil {
		return fmt.Errorf("prune old source messages: %w", err)
	}
	return nil
}
