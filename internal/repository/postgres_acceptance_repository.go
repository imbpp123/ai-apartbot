package repository

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"apartbot/internal/domain"
)

type PostgresAcceptanceRepository struct {
	db matchingDatabase
}

func NewPostgresAcceptanceRepository(db matchingDatabase) *PostgresAcceptanceRepository {
	return &PostgresAcceptanceRepository{db: db}
}

func (r *PostgresAcceptanceRepository) AcceptanceBatch(ctx context.Context, accountID int64, source string, notBefore time.Time,
	prepare func(domain.SourceMessage, domain.User, *domain.ApartmentFilter) (domain.AcceptanceResult, error)) (bool, error) {
	tx, err := r.db.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead})
	if err != nil {
		return false, fmt.Errorf("begin acceptance batch: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	messages, err := readAcceptanceMessages(ctx, tx, accountID, source, notBefore)
	if err != nil || len(messages) == 0 {
		return false, err
	}
	var user domain.User
	err = tx.QueryRow(ctx, `SELECT id, telegram_id FROM users WHERE telegram_id = $1 FOR SHARE`, strconv.FormatInt(accountID, 10)).Scan(&user.ID, &user.TelegramID)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, fmt.Errorf("acceptance recipient must first start the bot: %w", domain.ErrUserNotFound)
	}
	if err != nil {
		return false, fmt.Errorf("read acceptance recipient: %w", err)
	}
	filter, err := readDeliveryFilter(ctx, tx, user.ID)
	if err != nil {
		return false, err
	}
	listings := NewPostgresListingRepository(tx)
	for _, message := range messages {
		result, err := prepare(message, user, filter)
		if errors.Is(err, domain.ErrNotificationExpired) {
			continue
		}
		if err != nil {
			return false, err
		}
		if result.Notification.UserID != user.ID || result.Notification.TelegramID != user.TelegramID ||
			result.Notification.SourceMessageID != message.ID || result.ParseResult.SourceMessageID != message.ID {
			return false, fmt.Errorf("acceptance result must belong to its source account and message")
		}
		if err := listings.SaveResult(ctx, result.ParseResult); err != nil {
			return false, err
		}
		if result.ParseResult.Status == "parsed" {
			if err := tx.QueryRow(ctx, "SELECT id FROM listings WHERE source_message_id = $1", message.ID).Scan(&result.Notification.ListingID); err != nil {
				return false, fmt.Errorf("read acceptance listing identity: %w", err)
			}
		}
		if err := saveAcceptanceNotification(ctx, tx, result.Notification); err != nil {
			return false, err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return false, fmt.Errorf("commit acceptance batch: %w", err)
	}
	return true, nil
}

func readAcceptanceMessages(ctx context.Context, tx pgx.Tx, accountID int64, source string, notBefore time.Time) ([]domain.SourceMessage, error) {
	rows, err := tx.Query(ctx, `SELECT m.id, m.account_id, m.source, m.message_id, m.sent_at, m.text, m.payload
		FROM source_messages m WHERE m.account_id = $1 AND m.source = $2 AND m.sent_at >= $3
		AND NOT EXISTS (SELECT 1 FROM listing_notifications n WHERE n.kind = 'acceptance' AND n.source_message_id = m.id)
		ORDER BY m.message_id LIMIT 100 FOR UPDATE OF m SKIP LOCKED`, accountID, source, notBefore)
	if err != nil {
		return nil, fmt.Errorf("read acceptance messages: %w", err)
	}
	defer rows.Close()
	var messages []domain.SourceMessage
	for rows.Next() {
		var message domain.SourceMessage
		if err := rows.Scan(&message.ID, &message.AccountID, &message.Source, &message.MessageID, &message.SentAt, &message.Text, &message.Payload); err != nil {
			return nil, fmt.Errorf("read acceptance message: %w", err)
		}
		messages = append(messages, message)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read acceptance messages: %w", err)
	}
	return messages, nil
}

func saveAcceptanceNotification(ctx context.Context, tx pgx.Tx, n domain.Notification) error {
	if n.ID == uuid.Nil || n.Kind != "acceptance" || n.SourceMessageID == uuid.Nil || n.UserID == uuid.Nil || n.TelegramID == "" || n.Text == "" || n.Status != "pending" {
		return fmt.Errorf("invalid acceptance notification")
	}
	snapshot, err := encodeFilterSnapshot(n.FilterSnapshot)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `INSERT INTO listing_notifications
		(id, user_id, listing_id, telegram_id, url, filter_snapshot, text, created_at, expires_at, status,
		kind, source_message_id, acceptance_status, acceptance_reason)
		SELECT $1, $2, $3::uuid, $4, $5, $6::jsonb, $7, $8, $9, 'pending', 'acceptance', $10, $11, $12
		WHERE $9::timestamptz >= clock_timestamp()
		ON CONFLICT (user_id, source_message_id) WHERE kind = 'acceptance' DO NOTHING`,
		n.ID, n.UserID, nullableID(n.ListingID), n.TelegramID, n.URL, snapshot, n.Text, n.CreatedAt, n.ExpiresAt,
		n.SourceMessageID, n.AcceptanceStatus, n.AcceptanceReason)
	if err != nil {
		return fmt.Errorf("save acceptance notification: %w", err)
	}
	return nil
}
