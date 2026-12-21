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

// usageRetentionDays is how long daily usage rows are kept.
const usageRetentionDays = 30

type usageDatabase interface {
	BeginTx(context.Context, pgx.TxOptions) (pgx.Tx, error)
	Exec(context.Context, string, ...any) (pgconn.CommandTag, error)
}

type PostgresUsageRepository struct {
	db usageDatabase
}

func NewPostgresUsageRepository(db usageDatabase) *PostgresUsageRepository {
	return &PostgresUsageRepository{db: db}
}

// Reserve decides one message of a user on the given calendar day and stores
// the result in one transaction. The global row is locked before the user row,
// so parallel calls wait and no limit can be passed.
func (r *PostgresUsageRepository) Reserve(ctx context.Context, userID uuid.UUID, day time.Time, limits domain.UsageLimits) (domain.UsageDecision, error) {
	if userID == uuid.Nil {
		return domain.UsageDecision{}, fmt.Errorf("usage user ID is required")
	}

	if limits.User < 1 || limits.Global < 1 {
		return domain.UsageDecision{}, fmt.Errorf("usage limits must be positive")
	}

	date := day.Format(time.DateOnly)
	tx, err := r.db.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return domain.UsageDecision{}, fmt.Errorf("begin usage reserve: %w", err)
	}

	defer func() { _ = tx.Rollback(ctx) }()

	created, err := tx.Exec(ctx, `INSERT INTO ai_daily_usage (id, day) VALUES ($1, $2::date) ON CONFLICT (day) DO NOTHING`, uuid.NewString(), date)
	if err != nil {
		return domain.UsageDecision{}, fmt.Errorf("create daily usage: %w", err)
	}

	if created.RowsAffected() == 1 {
		if err := deleteOldUsage(ctx, tx, date); err != nil {
			return domain.UsageDecision{}, err
		}
	}

	var counters domain.UsageCounters
	if err := tx.QueryRow(ctx, `SELECT turns, alerted FROM ai_daily_usage WHERE day = $1::date FOR UPDATE`, date).Scan(&counters.GlobalTurns, &counters.Alerted); err != nil {
		return domain.UsageDecision{}, fmt.Errorf("lock daily usage: %w", err)
	}

	if _, err := tx.Exec(ctx, `INSERT INTO ai_user_daily_usage (id, user_id, day) VALUES ($1, $2, $3::date) ON CONFLICT (user_id, day) DO NOTHING`, uuid.NewString(), userID.String(), date); err != nil {
		return domain.UsageDecision{}, fmt.Errorf("create user usage: %w", err)
	}

	if err := tx.QueryRow(ctx, `SELECT turns, notified FROM ai_user_daily_usage WHERE user_id = $1 AND day = $2::date FOR UPDATE`, userID.String(), date).Scan(&counters.UserTurns, &counters.Notified); err != nil {
		return domain.UsageDecision{}, fmt.Errorf("lock user usage: %w", err)
	}

	decision, next := domain.DecideUsage(counters, limits)
	if _, err := tx.Exec(ctx, `UPDATE ai_daily_usage SET turns = $2, alerted = $3 WHERE day = $1::date`, date, next.GlobalTurns, next.Alerted); err != nil {
		return domain.UsageDecision{}, fmt.Errorf("update daily usage: %w", err)
	}

	if _, err := tx.Exec(ctx, `UPDATE ai_user_daily_usage SET turns = $3, notified = $4 WHERE user_id = $1 AND day = $2::date`, userID.String(), date, next.UserTurns, next.Notified); err != nil {
		return domain.UsageDecision{}, fmt.Errorf("update user usage: %w", err)
	}

	if err := tx.Commit(ctx); err != nil {
		return domain.UsageDecision{}, fmt.Errorf("commit usage reserve: %w", err)
	}

	return decision, nil
}

// ReleaseNotice marks the limit notice of a user on the given calendar day as
// not sent.
func (r *PostgresUsageRepository) ReleaseNotice(ctx context.Context, userID uuid.UUID, day time.Time) error {
	if _, err := r.db.Exec(ctx, `UPDATE ai_user_daily_usage SET notified = false WHERE user_id = $1 AND day = $2::date`, userID.String(), day.Format(time.DateOnly)); err != nil {
		return fmt.Errorf("release usage notice: %w", err)
	}

	return nil
}

func deleteOldUsage(ctx context.Context, tx pgx.Tx, date string) error {
	if _, err := tx.Exec(ctx, `DELETE FROM ai_user_daily_usage WHERE day < $1::date - $2::int`, date, usageRetentionDays); err != nil {
		return fmt.Errorf("delete old user usage: %w", err)
	}

	if _, err := tx.Exec(ctx, `DELETE FROM ai_daily_usage WHERE day < $1::date - $2::int`, date, usageRetentionDays); err != nil {
		return fmt.Errorf("delete old daily usage: %w", err)
	}

	return nil
}
