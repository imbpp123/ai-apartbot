package repository

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"apartbot/internal/domain"
)

// historyLimit is the number of last messages that the model sees.
const historyLimit = 30

type conversationDatabase interface {
	Exec(context.Context, string, ...any) (pgconn.CommandTag, error)
	Query(context.Context, string, ...any) (pgx.Rows, error)
}

type PostgresConversationRepository struct {
	db conversationDatabase
}

func NewPostgresConversationRepository(db conversationDatabase) *PostgresConversationRepository {
	return &PostgresConversationRepository{db: db}
}

func (r *PostgresConversationRepository) Append(ctx context.Context, id uuid.UUID, m domain.Message) error {
	_, err := r.db.Exec(ctx, `INSERT INTO messages (user_id, role, content, id) VALUES ($1, $2, $3, COALESCE($4::uuid, gen_random_uuid()))`, id.String(), string(m.Role), m.Content, nullableID(m.ID))
	if err != nil {
		return fmt.Errorf("append message: %w", err)
	}

	return nil
}

func (r *PostgresConversationRepository) Read(ctx context.Context, id uuid.UUID) ([]domain.Message, error) {
	rows, err := r.db.Query(ctx, `SELECT id, role, content FROM (
			SELECT id, role, content, sequence FROM messages WHERE user_id = $1 ORDER BY sequence DESC LIMIT $2
		) recent ORDER BY sequence`, id.String(), historyLimit)
	if err != nil {
		return nil, fmt.Errorf("read conversation: %w", err)
	}
	defer rows.Close()

	var messages []domain.Message
	for rows.Next() {
		var message domain.Message
		if err := rows.Scan(&message.ID, &message.Role, &message.Content); err != nil {
			return nil, fmt.Errorf("read message: %w", err)
		}

		messages = append(messages, message)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read conversation: %w", err)
	}

	return messages, nil
}

// DeleteOld deletes messages of all users older than one month.
func (r *PostgresConversationRepository) DeleteOld(ctx context.Context) error {
	_, err := r.db.Exec(ctx, `DELETE FROM messages WHERE created_at < now() - interval '1 month'`)
	if err != nil {
		return fmt.Errorf("delete old messages: %w", err)
	}

	return nil
}
