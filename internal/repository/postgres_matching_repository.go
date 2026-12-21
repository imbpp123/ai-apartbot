package repository

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"apartbot/internal/domain"
)

type matchingDatabase interface {
	BeginTx(context.Context, pgx.TxOptions) (pgx.Tx, error)
}

type PostgresMatchingRepository struct {
	db matchingDatabase
}

func NewPostgresMatchingRepository(db matchingDatabase) *PostgresMatchingRepository {
	return &PostgresMatchingRepository{db: db}
}

func (r *PostgresMatchingRepository) MatchBatch(ctx context.Context, accountID int64, source string, notBefore time.Time,
	prepare func([]domain.MatchingListing, []domain.Subscription) ([]domain.Notification, error)) (bool, error) {
	tx, err := r.db.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead})
	if err != nil {
		return false, fmt.Errorf("begin matching: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	listings, err := readMatchingListings(ctx, tx, accountID, source, notBefore)
	if err != nil || len(listings) == 0 {
		return false, err
	}

	after := uuid.Nil
	for {
		subscriptions, err := readSubscriptions(ctx, tx, after)
		if err != nil {
			return false, err
		}
		if len(subscriptions) == 0 {
			break
		}
		notifications, err := prepare(listings, subscriptions)
		if err != nil {
			return false, err
		}
		for _, notification := range notifications {
			if err := saveNotification(ctx, tx, notification); err != nil {
				return false, err
			}
		}
		after = subscriptions[len(subscriptions)-1].Filter.ID
	}

	for _, candidate := range listings {
		if _, err := tx.Exec(ctx, `UPDATE listings SET matched_parse_at = $2 WHERE id = $1`, candidate.Listing.ID, candidate.ParsedAt); err != nil {
			return false, fmt.Errorf("mark listing matched: %w", err)
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return false, fmt.Errorf("commit matching: %w", err)
	}
	return true, nil
}

func readMatchingListings(ctx context.Context, tx pgx.Tx, accountID int64, source string, notBefore time.Time) ([]domain.MatchingListing, error) {
	rows, err := tx.Query(ctx, `SELECT l.id, l.source_message_id, l.rental_period, l.rooms, l.price_eur,
		l.address, l.url, l.external_id, l.area, l.paywall, l.exchange_required, l.localities, p.parser, m.sent_at, p.processed_at
		FROM listings l JOIN source_messages m ON m.id = l.source_message_id
		JOIN listing_parse_results p ON p.source_message_id = m.id
		WHERE m.account_id = $1 AND m.source = $2 AND m.sent_at >= $3 AND p.status = 'parsed'
		AND l.matched_parse_at IS DISTINCT FROM p.processed_at
		ORDER BY l.id LIMIT 100 FOR UPDATE OF l, p SKIP LOCKED`, accountID, source, notBefore)
	if err != nil {
		return nil, fmt.Errorf("read unmatched listings: %w", err)
	}
	defer rows.Close()
	var listings []domain.MatchingListing
	for rows.Next() {
		var candidate domain.MatchingListing
		l := &candidate.Listing
		if err := rows.Scan(&l.ID, &l.SourceMessageID, &l.RentalPeriod, &l.Rooms, &l.PriceEUR, &l.Address, &l.URL,
			&l.ExternalID, &l.Area, &l.Paywall, &l.ExchangeRequired, &l.Localities, &l.Parser, &candidate.SentAt, &candidate.ParsedAt); err != nil {
			return nil, fmt.Errorf("read unmatched listing: %w", err)
		}
		listings = append(listings, candidate)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read unmatched listings: %w", err)
	}
	return listings, nil
}

func readSubscriptions(ctx context.Context, tx pgx.Tx, after uuid.UUID) ([]domain.Subscription, error) {
	rows, err := tx.Query(ctx, `SELECT f.id, f.user_id, u.telegram_id, f.rental_period, f.rooms_min, f.rooms_max,
		f.price_min, f.price_max, f.location, f.space_min, f.space_max, f.notification_language, f.rooms_exact
		FROM filters f JOIN users u ON u.id = f.user_id
		WHERE f.state = 'active' AND f.id > $1 AND u.telegram_id IS NOT NULL AND u.telegram_id <> ''
		ORDER BY f.id LIMIT 100 FOR SHARE OF f, u`, after)
	if err != nil {
		return nil, fmt.Errorf("read active subscriptions: %w", err)
	}
	defer rows.Close()
	var subscriptions []domain.Subscription
	for rows.Next() {
		var subscription domain.Subscription
		f := &subscription.Filter
		var rooms domain.RoomFilter
		var price, space domain.IntRange
		if err := rows.Scan(&f.ID, &subscription.UserID, &subscription.TelegramID, &f.RentalPeriod, &rooms.Min, &rooms.Max,
			&price.Min, &price.Max, &f.Location, &space.Min, &space.Max, &f.NotificationLanguage, &rooms.Exact); err != nil {
			return nil, fmt.Errorf("read active subscription: %w", err)
		}
		setFilterRanges(f, rooms, price, space)
		subscription.Filter = f.Clone()
		subscriptions = append(subscriptions, subscription)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read active subscriptions: %w", err)
	}
	return subscriptions, nil
}

// saveNotification queues a notification. A user gets each URL only once, but a
// notification that was never sent is queued again.
func saveNotification(ctx context.Context, tx pgx.Tx, notification domain.Notification) error {
	if notification.ID == uuid.Nil || notification.UserID == uuid.Nil || notification.ListingID == uuid.Nil ||
		notification.FilterSnapshot.ID == uuid.Nil || notification.Status != "pending" || strings.TrimSpace(notification.Text) == "" ||
		notification.URL == "" || notification.TelegramID == "" || notification.CreatedAt.IsZero() || notification.ExpiresAt.Before(notification.CreatedAt) {
		return fmt.Errorf("invalid listing notification")
	}
	if err := notification.FilterSnapshot.Validate(); err != nil {
		return fmt.Errorf("invalid notification filter: %w", err)
	}
	snapshot, err := encodeFilterSnapshot(notification.FilterSnapshot)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `INSERT INTO listing_notifications
		(id, user_id, listing_id, telegram_id, url, filter_snapshot, text, created_at, expires_at, status)
		SELECT $1, $2, $3, $4, $5, $6::jsonb, $7, $8, $9, $10 WHERE $9::timestamptz >= clock_timestamp()
		ON CONFLICT (user_id, url) WHERE kind = 'listing' DO UPDATE SET
		listing_id = EXCLUDED.listing_id, telegram_id = EXCLUDED.telegram_id, filter_snapshot = EXCLUDED.filter_snapshot,
		text = EXCLUDED.text, created_at = EXCLUDED.created_at, expires_at = EXCLUDED.expires_at, status = 'pending',
		attempts = 0, next_attempt_at = now(), last_error_code = ''
		WHERE listing_notifications.status IN ('expired', 'failed', 'cancelled')`, notification.ID, notification.UserID, notification.ListingID,
		notification.TelegramID, notification.URL, snapshot, notification.Text, notification.CreatedAt, notification.ExpiresAt, notification.Status)
	if err != nil {
		return fmt.Errorf("save listing notification: %w", err)
	}
	return nil
}

func encodeFilterSnapshot(filter domain.ApartmentFilter) ([]byte, error) {
	return json.Marshal(struct {
		ID       uuid.UUID              `json:"id"`
		Language string                 `json:"language"`
		Filter   domain.ApartmentFilter `json:"conditions"`
	}{filter.ID, filter.NotificationLanguage, filter})
}
