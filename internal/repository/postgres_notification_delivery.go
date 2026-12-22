package repository

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"apartbot/internal/domain"
)

type deliveryDatabase interface {
	matchingDatabase
	rowDatabase
}

type PostgresNotificationDelivery struct {
	db deliveryDatabase
}

func NewPostgresNotificationDelivery(db deliveryDatabase) *PostgresNotificationDelivery {
	return &PostgresNotificationDelivery{db: db}
}

// DeleteOld deletes notifications older than one month. Their listings stay.
func (r *PostgresNotificationDelivery) DeleteOld(ctx context.Context) error {
	if _, err := r.db.Exec(ctx, `DELETE FROM listing_notifications WHERE created_at < now() - interval '1 month'`); err != nil {
		return fmt.Errorf("delete old notifications: %w", err)
	}

	return nil
}

func (r *PostgresNotificationDelivery) Claim(ctx context.Context, token uuid.UUID, now, until time.Time) (domain.NotificationDelivery, error) {
	if token == uuid.Nil || !until.After(now) {
		return domain.NotificationDelivery{}, fmt.Errorf("invalid delivery claim")
	}
	var delivery domain.NotificationDelivery
	// One user gets one notification at a time, so a long queue of one user
	// does not hold the workers that serve other users.
	err := r.db.QueryRow(ctx, `WITH candidate AS (
		SELECT id FROM listing_notifications waiting
		WHERE ((status = 'pending' AND next_attempt_at <= $2) OR (status = 'sending' AND lease_until <= $2))
		AND expires_at > $2 AND attempts < $4
		AND NOT EXISTS (SELECT 1 FROM listing_notifications busy
			WHERE busy.user_id = waiting.user_id AND busy.status = 'sending' AND busy.lease_until > $2)
		ORDER BY expires_at, created_at, id LIMIT 1 FOR UPDATE SKIP LOCKED
	)
	UPDATE listing_notifications n SET status = 'sending', claim_token = $1, lease_until = $3
	FROM candidate c WHERE n.id = c.id
	RETURNING n.id, n.user_id, n.listing_id, n.telegram_id, n.url, n.text, n.created_at, n.expires_at,
		n.status, n.attempts, n.claim_token, n.lease_until, n.kind`, token, now, until, domain.MaxDeliveryAttempts).
		Scan(&delivery.ID, &delivery.UserID, &delivery.ListingID, &delivery.TelegramID, &delivery.URL, &delivery.Text,
			&delivery.CreatedAt, &delivery.ExpiresAt, &delivery.Status, &delivery.Attempts, &delivery.ClaimToken, &delivery.LeaseUntil, &delivery.Kind)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.NotificationDelivery{}, domain.ErrNoNotification
	}
	if err != nil {
		return domain.NotificationDelivery{}, fmt.Errorf("claim notification: %w", err)
	}
	return delivery, nil
}

// CloseStale ends notifications that expired or used all attempts and returns
// how many of each it closed.
func (r *PostgresNotificationDelivery) CloseStale(ctx context.Context, now time.Time) (int, int, error) {
	var expired, failed int
	err := r.db.QueryRow(ctx, `WITH stale AS (
		SELECT id FROM listing_notifications
		WHERE (status = 'pending' OR (status = 'sending' AND lease_until <= $1)) AND (expires_at <= $1 OR attempts >= $2)
		FOR UPDATE SKIP LOCKED
	), closed AS (
		UPDATE listing_notifications n SET status = CASE WHEN expires_at <= $1 THEN 'expired' ELSE 'failed' END,
		last_error_code = CASE WHEN expires_at <= $1 THEN 'expired' ELSE 'attempts_exhausted' END,
		claim_token = NULL, lease_until = NULL
		FROM stale WHERE n.id = stale.id RETURNING n.status
	) SELECT count(*) FILTER (WHERE status = 'expired'), count(*) FILTER (WHERE status = 'failed') FROM closed`,
		now, domain.MaxDeliveryAttempts).Scan(&expired, &failed)
	if err != nil {
		return 0, 0, fmt.Errorf("close stale notifications: %w", err)
	}

	return expired, failed, nil
}

func (r *PostgresNotificationDelivery) Prepare(ctx context.Context, claim domain.NotificationDelivery, now, until time.Time,
	prepare func(domain.DeliveryState) (domain.Notification, error)) (domain.NotificationDelivery, error) {
	tx, err := r.db.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead})
	if err != nil {
		return domain.NotificationDelivery{}, fmt.Errorf("begin delivery preparation: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	state, err := readDeliveryState(ctx, tx, claim, now)
	if err != nil {
		return domain.NotificationDelivery{}, err
	}
	notification, err := prepare(state)
	if err != nil {
		return domain.NotificationDelivery{}, err
	}
	snapshot, err := encodeFilterSnapshot(notification.FilterSnapshot)
	if err != nil {
		return domain.NotificationDelivery{}, err
	}
	if _, err := tx.Exec(ctx, `UPDATE listing_notifications SET text = $2, filter_snapshot = $3::jsonb,
		expires_at = LEAST(expires_at, $4), attempts = attempts + 1, lease_until = $5,
		acceptance_status = $6, acceptance_reason = $7 WHERE id = $1`,
		claim.ID, notification.Text, snapshot, notification.ExpiresAt, until, notification.AcceptanceStatus, notification.AcceptanceReason); err != nil {
		return domain.NotificationDelivery{}, fmt.Errorf("prepare notification attempt: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return domain.NotificationDelivery{}, fmt.Errorf("commit delivery preparation: %w", err)
	}
	state.Delivery.Notification = notification
	state.Delivery.Attempts++
	state.Delivery.LeaseUntil = until
	return state.Delivery, nil
}

func readDeliveryState(ctx context.Context, tx pgx.Tx, claim domain.NotificationDelivery, now time.Time) (domain.DeliveryState, error) {
	var state domain.DeliveryState
	d := &state.Delivery
	err := tx.QueryRow(ctx, `SELECT id, user_id, COALESCE(listing_id, '00000000-0000-0000-0000-000000000000'::uuid), telegram_id, url, text, created_at, expires_at, attempts,
		kind, COALESCE(source_message_id, '00000000-0000-0000-0000-000000000000'::uuid)
		FROM listing_notifications WHERE id = $1 AND status = 'sending' AND claim_token = $2 AND lease_until > $3
		AND attempts < $4 FOR UPDATE`, claim.ID, claim.ClaimToken, now, domain.MaxDeliveryAttempts).
		Scan(&d.ID, &d.UserID, &d.ListingID, &d.TelegramID, &d.URL, &d.Text, &d.CreatedAt, &d.ExpiresAt, &d.Attempts, &d.Kind, &d.SourceMessageID)
	if errors.Is(err, pgx.ErrNoRows) {
		return state, domain.ErrDeliveryLost
	}
	if err != nil {
		return state, fmt.Errorf("read notification claim: %w", err)
	}
	d.ClaimToken, d.LeaseUntil, d.Status = claim.ClaimToken, claim.LeaseUntil, "sending"
	if d.Kind == "acceptance" {
		err := tx.QueryRow(ctx, `SELECT m.sent_at, m.account_id, m.message_id, p.status, p.reason_code
			FROM source_messages m JOIN listing_parse_results p ON p.source_message_id = m.id
			WHERE m.id = $1 FOR SHARE OF m, p`, d.SourceMessageID).
			Scan(&state.SentAt, &state.SourceAccountID, &state.SourceMessageNumber, &state.ParseStatus, &state.ParseReasonCode)
		if errors.Is(err, pgx.ErrNoRows) {
			return state, domain.ErrNotificationCancelled
		}
		if err != nil {
			return state, fmt.Errorf("read acceptance source: %w", err)
		}
	}
	if d.ListingID != uuid.Nil {
		l := &state.Listing
		err = tx.QueryRow(ctx, `SELECT l.id, l.source_message_id, l.rental_period, l.rooms, l.price_eur, l.address,
		l.url, l.external_id, l.area, l.paywall, l.exchange_required, l.localities, p.parser, m.sent_at, m.account_id, p.status
		FROM listings l JOIN source_messages m ON m.id = l.source_message_id
		JOIN listing_parse_results p ON p.source_message_id = m.id WHERE l.id = $1 FOR SHARE OF l, m, p`, d.ListingID).
			Scan(&l.ID, &l.SourceMessageID, &l.RentalPeriod, &l.Rooms, &l.PriceEUR, &l.Address, &l.URL, &l.ExternalID,
				&l.Area, &l.Paywall, &l.ExchangeRequired, &l.Localities, &l.Parser, &state.SentAt, &state.SourceAccountID, &state.ParseStatus)
		if errors.Is(err, pgx.ErrNoRows) {
			return state, domain.ErrNotificationCancelled
		}
		if err != nil {
			return state, fmt.Errorf("read notification listing: %w", err)
		}
	}

	err = tx.QueryRow(ctx, `SELECT COALESCE(telegram_id, ''), telegram_delivery_blocked, telegram_delivery_epoch
		FROM users WHERE id = $1 FOR SHARE`, d.UserID).
		Scan(&state.TelegramID, &state.Recipient.Blocked, &state.Recipient.Epoch)
	if err != nil {
		return state, fmt.Errorf("read notification recipient: %w", err)
	}
	d.RecipientEpoch = state.Recipient.Epoch
	state.Filter, err = readDeliveryFilter(ctx, tx, d.UserID)
	return state, err
}

func readDeliveryFilter(ctx context.Context, tx pgx.Tx, userID uuid.UUID) (*domain.ApartmentFilter, error) {
	var filter domain.ApartmentFilter
	var rooms domain.RoomFilter
	var price, space domain.IntRange
	err := tx.QueryRow(ctx, `SELECT id, rental_period, rooms_min, rooms_max, price_min, price_max, location,
		space_min, space_max, notification_language, rooms_exact FROM filters WHERE user_id = $1 AND state = 'active' FOR SHARE`, userID).
		Scan(&filter.ID, &filter.RentalPeriod, &rooms.Min, &rooms.Max, &price.Min, &price.Max, &filter.Location,
			&space.Min, &space.Max, &filter.NotificationLanguage, &rooms.Exact)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read notification filter: %w", err)
	}
	setFilterRanges(&filter, rooms, price, space)
	return &filter, nil
}

func (r *PostgresNotificationDelivery) Finish(ctx context.Context, claim domain.NotificationDelivery, result domain.DeliveryResult) error {
	switch result.Status {
	case "sent":
		if result.MessageID <= 0 || result.SentAt.IsZero() {
			return fmt.Errorf("sent notification needs a Telegram message ID and time")
		}
	case "pending":
		if result.NextAttemptAt.IsZero() {
			return fmt.Errorf("pending notification needs a retry time")
		}
	case "expired", "cancelled", "failed":
	default:
		return fmt.Errorf("invalid delivery result status")
	}
	var id uuid.UUID
	err := r.db.QueryRow(ctx, `WITH finished AS (
		UPDATE listing_notifications SET status = $3, last_error_code = $4,
		next_attempt_at = COALESCE($5::timestamptz, next_attempt_at), sent_at = $6, telegram_message_id = $7,
		claim_token = NULL, lease_until = NULL
		WHERE id = $1 AND status = 'sending' AND claim_token = $2 RETURNING id, user_id, telegram_id
	), blocked AS (
		UPDATE users u SET telegram_delivery_blocked = true FROM finished n
		WHERE u.id = n.user_id AND u.telegram_id = n.telegram_id AND u.telegram_delivery_epoch = $8 AND $4 = 'forbidden'
	) SELECT id FROM finished`, claim.ID, claim.ClaimToken, result.Status, result.ErrorCode,
		nullableTime(result.NextAttemptAt), nullableTime(result.SentAt), nullableMessageID(result.MessageID), claim.RecipientEpoch).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.ErrDeliveryLost
	}
	if err != nil {
		return fmt.Errorf("save notification delivery result: %w", err)
	}
	return nil
}

func (r *PostgresNotificationDelivery) TelegramRecipient(ctx context.Context, telegramID string) (domain.TelegramRecipient, error) {
	var recipient domain.TelegramRecipient
	err := r.db.QueryRow(ctx, `SELECT telegram_delivery_blocked, telegram_delivery_epoch FROM users WHERE telegram_id = $1`, telegramID).
		Scan(&recipient.Blocked, &recipient.Epoch)
	if errors.Is(err, pgx.ErrNoRows) {
		return recipient, domain.ErrUserNotFound
	}
	if err != nil {
		return recipient, fmt.Errorf("read Telegram recipient state: %w", err)
	}
	return recipient, nil
}

func (r *PostgresNotificationDelivery) BlockTelegram(ctx context.Context, telegramID string, epoch int64) error {
	_, err := r.db.Exec(ctx, `UPDATE users SET telegram_delivery_blocked = true WHERE telegram_id = $1 AND telegram_delivery_epoch = $2`, telegramID, epoch)
	if err != nil {
		return fmt.Errorf("save Telegram recipient state: %w", err)
	}
	return nil
}

func nullableTime(value time.Time) any {
	if value.IsZero() {
		return nil
	}
	return value
}

func nullableMessageID(value int) any {
	if value == 0 {
		return nil
	}
	return value
}
