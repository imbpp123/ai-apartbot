package repository

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"apartbot/internal/domain"
)

func registerUsageUser(t *testing.T, db *postgresTestDatabase) uuid.UUID {
	t.Helper()
	user := domain.User{ID: uuid.New(), TelegramID: uuid.NewString()}
	if _, err := NewPostgresUserRepository(db.pool).RegisterTelegram(t.Context(), user); err != nil {
		t.Fatal(err)
	}

	return user.ID
}

func reserveInParallel(t *testing.T, usage *PostgresUsageRepository, users []uuid.UUID, calls int, day time.Time, limits domain.UsageLimits) map[domain.UsageOutcome]int {
	t.Helper()
	var mu sync.Mutex
	var wg sync.WaitGroup
	outcomes := map[domain.UsageOutcome]int{}
	for i := range calls {
		wg.Add(1)
		go func(user uuid.UUID) {
			defer wg.Done()
			decision, err := usage.Reserve(context.Background(), user, day, limits)
			if err != nil {
				t.Error(err)
				return
			}

			mu.Lock()
			outcomes[decision.Outcome]++
			mu.Unlock()
		}(users[i%len(users)])
	}

	wg.Wait()
	return outcomes
}

func TestUsageReserveUserLimitInParallel(t *testing.T) {
	db := newPostgresTestDatabase(t)
	usage := NewPostgresUsageRepository(db.pool)
	user := registerUsageUser(t, db)
	day := time.Date(2026, 12, 21, 0, 0, 0, 0, time.UTC)
	outcomes := reserveInParallel(t, usage, []uuid.UUID{user}, 50, day, domain.UsageLimits{User: 20, Global: 1000})
	if outcomes[domain.UsageAllowed] != 20 || outcomes[domain.UsageUserLimit] != 30 {
		t.Fatalf("unexpected outcomes %v", outcomes)
	}

	var turns int
	var notified bool
	if err := db.pool.QueryRow(t.Context(), "SELECT turns, notified FROM ai_user_daily_usage WHERE user_id = $1", user).Scan(&turns, &notified); err != nil || turns != 20 || !notified {
		t.Fatal(turns, notified, err)
	}
}

func TestUsageReserveGlobalLimitInParallel(t *testing.T) {
	db := newPostgresTestDatabase(t)
	usage := NewPostgresUsageRepository(db.pool)
	var users []uuid.UUID
	for range 10 {
		users = append(users, registerUsageUser(t, db))
	}

	day := time.Date(2026, 12, 21, 0, 0, 0, 0, time.UTC)
	outcomes := reserveInParallel(t, usage, users, 50, day, domain.UsageLimits{User: 100, Global: 20})
	if outcomes[domain.UsageAllowed] != 20 || outcomes[domain.UsageGlobalLimit] != 30 {
		t.Fatalf("unexpected outcomes %v", outcomes)
	}

	var turns int
	var alerted bool
	if err := db.pool.QueryRow(t.Context(), "SELECT turns, alerted FROM ai_daily_usage WHERE day = '2026-12-21'").Scan(&turns, &alerted); err != nil || turns != 20 || !alerted {
		t.Fatal(turns, alerted, err)
	}
}

func TestUsageReserveDecisionsAndDays(t *testing.T) {
	db := newPostgresTestDatabase(t)
	usage := NewPostgresUsageRepository(db.pool)
	user := registerUsageUser(t, db)
	limits := domain.UsageLimits{User: 1, Global: 10}
	berlin, err := time.LoadLocation("Europe/Berlin")
	if err != nil {
		t.Fatal(err)
	}

	first := time.Date(2026, 12, 21, 23, 59, 59, 0, berlin)
	for i, want := range []domain.UsageDecision{
		{Outcome: domain.UsageAllowed},
		{Outcome: domain.UsageUserLimit, Notify: true},
		{Outcome: domain.UsageUserLimit},
	} {
		if got, err := usage.Reserve(t.Context(), user, first, limits); err != nil || got != want {
			t.Fatalf("message %d: got %+v, %v", i, got, err)
		}
	}

	if err := usage.ReleaseNotice(t.Context(), user, first); err != nil {
		t.Fatal(err)
	}

	want := domain.UsageDecision{Outcome: domain.UsageUserLimit, Notify: true}
	if got, err := usage.Reserve(t.Context(), user, first, limits); err != nil || got != want {
		t.Fatalf("after release: got %+v, %v", got, err)
	}

	if got, err := usage.Reserve(t.Context(), user, first.Add(time.Second), limits); err != nil || got != (domain.UsageDecision{Outcome: domain.UsageAllowed}) {
		t.Fatalf("next day: got %+v, %v", got, err)
	}

	if _, err := usage.Reserve(t.Context(), uuid.Nil, first, limits); err == nil {
		t.Fatal("empty user accepted")
	}

	if _, err := usage.Reserve(t.Context(), user, first, domain.UsageLimits{User: 0, Global: 1}); err == nil {
		t.Fatal("zero limit accepted")
	}
}

func TestUsageRetentionAndUserDelete(t *testing.T) {
	db := newPostgresTestDatabase(t)
	usage := NewPostgresUsageRepository(db.pool)
	user := registerUsageUser(t, db)
	limits := domain.UsageLimits{User: 5, Global: 10}
	old := time.Date(2026, 11, 20, 12, 0, 0, 0, time.UTC)
	kept := time.Date(2026, 11, 21, 12, 0, 0, 0, time.UTC)
	today := time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)
	for _, day := range []time.Time{old, kept} {
		if _, err := usage.Reserve(t.Context(), user, day, limits); err != nil {
			t.Fatal(err)
		}
	}

	if _, err := usage.Reserve(t.Context(), user, today, limits); err != nil {
		t.Fatal(err)
	}

	for _, table := range []string{"ai_daily_usage", "ai_user_daily_usage"} {
		var days []string
		rows, err := db.pool.Query(t.Context(), "SELECT day::text FROM "+table+" ORDER BY day")
		if err != nil {
			t.Fatal(err)
		}

		for rows.Next() {
			var day string
			if err := rows.Scan(&day); err != nil {
				t.Fatal(err)
			}

			days = append(days, day)
		}

		rows.Close()
		if len(days) != 2 || days[0] != "2026-11-21" || days[1] != "2026-12-21" {
			t.Fatalf("%s kept %v", table, days)
		}
	}

	if _, err := db.pool.Exec(t.Context(), "DELETE FROM users WHERE id = $1", user); err != nil {
		t.Fatal(err)
	}

	var rows int
	if err := db.pool.QueryRow(t.Context(), "SELECT count(*) FROM ai_user_daily_usage").Scan(&rows); err != nil || rows != 0 {
		t.Fatal("user usage remains after user delete", rows, err)
	}
}
