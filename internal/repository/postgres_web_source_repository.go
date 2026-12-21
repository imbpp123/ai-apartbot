package repository

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"apartbot/internal/domain"
)

type webSourceDatabase interface {
	Query(context.Context, string, ...any) (pgx.Rows, error)
	QueryRow(context.Context, string, ...any) pgx.Row
	Exec(context.Context, string, ...any) (pgconn.CommandTag, error)
	BeginTx(context.Context, pgx.TxOptions) (pgx.Tx, error)
}

// PostgresWebSourceRepository stores offers of web sources, which are
// identified by an external key instead of a Telegram message number.
type PostgresWebSourceRepository struct {
	db webSourceDatabase
}

func NewPostgresWebSourceRepository(db webSourceDatabase) *PostgresWebSourceRepository {
	return &PostgresWebSourceRepository{db: db}
}

func (r *PostgresWebSourceRepository) KnownKeys(ctx context.Context, accountID int64, source string, keys []string) (map[string]bool, error) {
	known := map[string]bool{}
	if len(keys) == 0 {
		return known, nil
	}

	rows, err := r.db.Query(ctx, `SELECT external_key FROM source_keys
		WHERE account_id = $1 AND source = $2 AND external_key = ANY($3::text[])`, accountID, source, keys)
	if err != nil {
		return nil, fmt.Errorf("read known source keys: %w", err)
	}
	defer rows.Close()

	for rows.Next() {
		var key string
		if err := rows.Scan(&key); err != nil {
			return nil, fmt.Errorf("read known source key: %w", err)
		}

		known[key] = true
	}

	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read known source keys: %w", err)
	}

	return known, nil
}

// SaveOffers saves the messages whose keys are new, numbered after the source
// cursor, and marks all seen keys as seen at now. It returns how many messages
// it saved.
func (r *PostgresWebSourceRepository) SaveOffers(ctx context.Context, accountID int64, source string, messages []domain.SourceMessage,
	seenKeys []string, now time.Time) (int, error) {
	tx, err := r.db.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return 0, fmt.Errorf("begin saving offers: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	cursor, err := lockCursor(ctx, tx, accountID, source)
	if err != nil {
		return 0, err
	}

	saved := 0
	for _, message := range messages {
		if message.ExternalKey == "" {
			return 0, fmt.Errorf("save offer: external key is required")
		}

		tag, err := tx.Exec(ctx, `INSERT INTO source_keys (id, account_id, source, external_key, first_seen_at, last_seen_at)
			VALUES ($1, $2, $3, $4, $5, $5) ON CONFLICT (account_id, source, external_key) DO NOTHING`,
			uuid.NewString(), accountID, source, message.ExternalKey, now)
		if err != nil {
			return 0, fmt.Errorf("save source key: %w", err)
		}

		if tag.RowsAffected() == 0 {
			continue
		}

		cursor++
		_, err = tx.Exec(ctx, `INSERT INTO source_messages (id, account_id, source, message_id, sent_at, text, payload, external_key)
			VALUES (COALESCE($1::uuid, gen_random_uuid()), $2, $3, $4, $5, $6, $7::jsonb, $8)`,
			nullableID(message.ID), accountID, source, cursor, message.SentAt, message.Text, string(message.Payload), message.ExternalKey)
		if err != nil {
			return 0, fmt.Errorf("save offer: %w", err)
		}

		saved++
	}

	if len(seenKeys) > 0 {
		_, err = tx.Exec(ctx, `UPDATE source_keys SET last_seen_at = GREATEST(last_seen_at, $4)
			WHERE account_id = $1 AND source = $2 AND external_key = ANY($3::text[])`, accountID, source, seenKeys, now)
		if err != nil {
			return 0, fmt.Errorf("mark source keys seen: %w", err)
		}
	}

	if _, err := tx.Exec(ctx, `UPDATE source_cursors SET message_id = $3 WHERE account_id = $1 AND source = $2`, accountID, source, cursor); err != nil {
		return 0, fmt.Errorf("save source cursor: %w", err)
	}

	if err := tx.Commit(ctx); err != nil {
		return 0, fmt.Errorf("commit offers: %w", err)
	}

	return saved, nil
}

func lockCursor(ctx context.Context, tx pgx.Tx, accountID int64, source string) (int, error) {
	_, err := tx.Exec(ctx, `INSERT INTO source_cursors (id, account_id, source, message_id) VALUES ($1, $2, $3, 0)
		ON CONFLICT (account_id, source) DO NOTHING`, uuid.NewString(), accountID, source)
	if err != nil {
		return 0, fmt.Errorf("create source cursor: %w", err)
	}

	var cursor int
	err = tx.QueryRow(ctx, `SELECT message_id FROM source_cursors WHERE account_id = $1 AND source = $2 FOR UPDATE`, accountID, source).Scan(&cursor)
	if err != nil {
		return 0, fmt.Errorf("lock source cursor: %w", err)
	}

	return cursor, nil
}

// PruneKeys deletes keys that the source has not shown for one month.
func (r *PostgresWebSourceRepository) PruneKeys(ctx context.Context, accountID int64, source string, now time.Time) error {
	_, err := r.db.Exec(ctx, `DELETE FROM source_keys WHERE account_id = $1 AND source = $2
		AND last_seen_at < ($3::timestamptz - interval '1 month')`, accountID, source, now)
	if err != nil {
		return fmt.Errorf("prune old source keys: %w", err)
	}

	return nil
}

// PruneExpired deletes messages older than one month. Keys and cursors stay.
func (r *PostgresWebSourceRepository) PruneExpired(ctx context.Context, accountID int64, source string, now time.Time) error {
	return NewPostgresSourceRepository(r.db).PruneExpired(ctx, accountID, source, now)
}
