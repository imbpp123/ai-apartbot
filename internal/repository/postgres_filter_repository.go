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

type PostgresFilterRepository struct {
	db rowDatabase
}

func NewPostgresFilterRepository(db rowDatabase) *PostgresFilterRepository {
	return &PostgresFilterRepository{db: db}
}

func (r *PostgresFilterRepository) ReadEditable(ctx context.Context, id uuid.UUID) (domain.ApartmentFilter, error) {
	return r.read(ctx, id, "editable")
}

func (r *PostgresFilterRepository) ReadActive(ctx context.Context, id uuid.UUID) (domain.ApartmentFilter, error) {
	return r.read(ctx, id, "active")
}

func (r *PostgresFilterRepository) SaveEditable(ctx context.Context, id uuid.UUID, f domain.ApartmentFilter) error {
	return r.save(ctx, id, "editable", f)
}

func (r *PostgresFilterRepository) SaveActive(ctx context.Context, id uuid.UUID, f domain.ApartmentFilter) error {
	return r.save(ctx, id, "active", f)
}

func (r *PostgresFilterRepository) read(ctx context.Context, id uuid.UUID, state string) (domain.ApartmentFilter, error) {
	var f domain.ApartmentFilter
	var rooms domain.RoomFilter
	var price, space domain.IntRange
	err := r.db.QueryRow(ctx, `
		SELECT id, rental_period, rooms_min, rooms_max, price_min, price_max, location, space_min, space_max, notification_language, rooms_exact
		FROM filters WHERE user_id = $1 AND state = $2`, id.String(), state).
		Scan(&f.ID, &f.RentalPeriod, &rooms.Min, &rooms.Max, &price.Min, &price.Max, &f.Location, &space.Min, &space.Max, &f.NotificationLanguage, &rooms.Exact)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.ApartmentFilter{}, fmt.Errorf("read %s filter for user %s: %w", state, id, domain.ErrFilterNotFound)
	}
	if err != nil {
		return domain.ApartmentFilter{}, fmt.Errorf("read %s filter: %w", state, err)
	}

	setFilterRanges(&f, rooms, price, space)

	return f.Clone(), nil
}

func (r *PostgresFilterRepository) save(ctx context.Context, id uuid.UUID, state string, f domain.ApartmentFilter) error {
	f = f.Clone()
	var rooms domain.RoomFilter
	var price, space domain.IntRange
	if f.Rooms != nil {
		rooms = *f.Rooms
	}
	if f.Price != nil {
		price = *f.Price
	}
	if f.Space != nil {
		space = *f.Space
	}

	_, err := r.db.Exec(ctx, `
		INSERT INTO filters (id, user_id, state, rental_period, rooms_min, rooms_max, price_min, price_max, location, space_min, space_max, notification_language, rooms_exact)
		VALUES ($13, $1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12)
		ON CONFLICT (user_id, state) DO UPDATE SET
		    rental_period = EXCLUDED.rental_period,
		    rooms_min = EXCLUDED.rooms_min, rooms_max = EXCLUDED.rooms_max, rooms_exact = EXCLUDED.rooms_exact,
		    price_min = EXCLUDED.price_min, price_max = EXCLUDED.price_max,
		    location = EXCLUDED.location,
		    space_min = EXCLUDED.space_min, space_max = EXCLUDED.space_max, notification_language = EXCLUDED.notification_language`,
		id.String(), state, f.RentalPeriod, rooms.Min, rooms.Max, price.Min, price.Max, f.Location, space.Min, space.Max, notificationLanguage(f.NotificationLanguage), rooms.Exact, uuid.NewString())
	if err != nil {
		return fmt.Errorf("save %s filter: %w", state, err)
	}

	return nil
}

func setFilterRanges(f *domain.ApartmentFilter, rooms domain.RoomFilter, price, space domain.IntRange) {
	if rooms.Min != nil || rooms.Max != nil || rooms.Exact != nil {
		f.Rooms = &rooms
	}
	if price.Min != nil || price.Max != nil {
		f.Price = &price
	}
	if space.Min != nil || space.Max != nil {
		f.Space = &space
	}
}

func notificationLanguage(language string) string {
	if language == "" {
		return "en"
	}
	return language
}
