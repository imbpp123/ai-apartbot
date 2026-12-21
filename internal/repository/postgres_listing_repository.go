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

type listingDatabase interface {
	Query(context.Context, string, ...any) (pgx.Rows, error)
	Exec(context.Context, string, ...any) (pgconn.CommandTag, error)
}

type PostgresListingRepository struct {
	db listingDatabase
}

func NewPostgresListingRepository(db listingDatabase) *PostgresListingRepository {
	return &PostgresListingRepository{db: db}
}

func (r *PostgresListingRepository) ReadPending(ctx context.Context, accountID int64, source, parser, version string, notBefore time.Time) ([]domain.SourceMessage, error) {
	rows, err := r.db.Query(ctx, `SELECT m.id, m.account_id, m.source, m.message_id, m.sent_at, m.text, m.payload
		FROM source_messages m LEFT JOIN listing_parse_results p ON p.source_message_id = m.id
		WHERE m.account_id = $1 AND m.source = $2 AND m.sent_at >= $5 AND
		(p.id IS NULL OR p.parser <> $3 OR p.version <> $4 OR p.status = 'pending')
		ORDER BY m.message_id LIMIT 100`, accountID, source, parser, version, notBefore)
	if err != nil {
		return nil, fmt.Errorf("read pending source messages: %w", err)
	}
	defer rows.Close()
	var messages []domain.SourceMessage
	for rows.Next() {
		var message domain.SourceMessage
		if err := rows.Scan(&message.ID, &message.AccountID, &message.Source, &message.MessageID, &message.SentAt, &message.Text, &message.Payload); err != nil {
			return nil, fmt.Errorf("read pending source message: %w", err)
		}
		messages = append(messages, message)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read pending source messages: %w", err)
	}
	return messages, nil
}

func (r *PostgresListingRepository) SaveResult(ctx context.Context, result domain.ListingParseResult) error {
	if result.ID == uuid.Nil {
		return fmt.Errorf("listing parse result ID is required")
	}
	var listing domain.Listing
	if result.Status == "parsed" {
		if result.Listing == nil {
			return fmt.Errorf("parsed result requires a listing")
		}
		listing = *result.Listing
		if listing.ID == uuid.Nil {
			return fmt.Errorf("listing ID is required")
		}
		if err := listing.Validate(); err != nil {
			return err
		}
	}
	_, err := r.db.Exec(ctx, `WITH saved_listing AS (
		INSERT INTO listings (id, source_message_id, rental_period, rooms, price_eur, address, url, external_id, area, paywall, exchange_required, localities)
		SELECT $1::uuid, $2::uuid, $4, $5::numeric, $6::bigint, $7, $8, $9, $10::numeric, $11::boolean, $17::boolean, COALESCE($18::text[], '{}')
		WHERE $3 = 'parsed'
		ON CONFLICT (source_message_id) DO UPDATE SET rental_period = EXCLUDED.rental_period, rooms = EXCLUDED.rooms,
		price_eur = EXCLUDED.price_eur, address = EXCLUDED.address, url = EXCLUDED.url,
		external_id = EXCLUDED.external_id, area = EXCLUDED.area, paywall = EXCLUDED.paywall, exchange_required = EXCLUDED.exchange_required, localities = EXCLUDED.localities
		RETURNING id)
		INSERT INTO listing_parse_results (id, source_message_id, parser, version, status, reason_code, reason)
		VALUES ($12::uuid, $2::uuid, $13, $14, $3, $15, $16)
		ON CONFLICT (source_message_id) DO UPDATE SET parser = EXCLUDED.parser, version = EXCLUDED.version,
		status = EXCLUDED.status, reason_code = EXCLUDED.reason_code, reason = EXCLUDED.reason, processed_at = now()`,
		listing.ID.String(), result.SourceMessageID.String(), result.Status, listing.RentalPeriod, listing.Rooms, listing.PriceEUR,
		listing.Address, listing.URL, listing.ExternalID, listing.Area, listing.Paywall, result.ID.String(), result.Parser, result.Version, result.ReasonCode, result.Reason, listing.ExchangeRequired, listing.Localities)
	if err != nil {
		return fmt.Errorf("save listing parse result: %w", err)
	}
	return nil
}
