package repository

import (
	"context"
	"errors"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"

	"apartbot/internal/domain"
	"apartbot/migrations"
)

type postgresTestDatabase struct {
	pool   *pgxpool.Pool
	config *pgxpool.Config
}

func newPostgresTestDatabase(t *testing.T) *postgresTestDatabase {
	t.Helper()
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("set TEST_DATABASE_URL to run PostgreSQL repository tests")
	}

	config, err := pgxpool.ParseConfig(url)
	if err != nil {
		t.Fatal("invalid TEST_DATABASE_URL")
	}

	admin, err := pgx.ConnectConfig(t.Context(), config.ConnConfig.Copy())
	if err != nil {
		t.Fatal("cannot connect to test PostgreSQL")
	}

	t.Cleanup(func() { _ = admin.Close(context.Background()) })
	schema := "repository_test_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	if _, err := admin.Exec(t.Context(), "CREATE SCHEMA "+schema); err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if _, err := admin.Exec(ctx, "DROP SCHEMA "+schema+" CASCADE"); err != nil {
			t.Error(err)
		}
	})
	config.ConnConfig.RuntimeParams["search_path"] = schema
	db := stdlib.OpenDB(*config.ConnConfig)
	defer func() { _ = db.Close() }()
	provider, err := migrations.NewProvider(db)
	if err != nil {
		t.Fatal(err)
	}

	if _, err := provider.Up(t.Context()); err != nil {
		t.Fatal(err)
	}

	pool, err := pgxpool.NewWithConfig(t.Context(), config)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(pool.Close)
	return &postgresTestDatabase{pool: pool, config: config}
}

func TestPostgresRepositoryPersistence(t *testing.T) {
	db := newPostgresTestDatabase(t)
	users := NewPostgresUserRepository(db.pool)
	filters := NewPostgresFilterRepository(db.pool)
	history := NewPostgresConversationRepository(db.pool)
	user := domain.User{ID: uuid.New(), TelegramID: "12345678901234567890"}
	other := domain.User{ID: uuid.New(), TelegramID: "42"}
	for _, value := range []domain.User{user, other} {
		if got, err := users.RegisterTelegram(t.Context(), value); err != nil || got != value {
			t.Fatal("user registration failed", got, err)
		}
	}

	if got, err := users.GetByTelegramID(t.Context(), "missing"); !errors.Is(err, domain.ErrUserNotFound) || got != (domain.User{}) {
		t.Fatal("missing user returned a value", got, err)
	}

	if f, err := filters.ReadEditable(t.Context(), user.ID); !errors.Is(err, domain.ErrFilterNotFound) || !f.Equal(domain.ApartmentFilter{}) {
		t.Fatal("missing editable filter did not return a domain error", f, err)
	}

	if f, err := filters.ReadActive(t.Context(), user.ID); !errors.Is(err, domain.ErrFilterNotFound) || !f.Equal(domain.ApartmentFilter{}) {
		t.Fatal("missing active filter did not return a domain error", f, err)
	}

	if len(readHistory(t, history, user.ID)) != 0 {
		t.Fatal("new user has history")
	}

	full := domain.ApartmentFilter{RentalPeriod: stringPtr("long"), Rooms: &domain.RoomFilter{Min: intPtr(1), Max: intPtr(3)}, Price: &domain.IntRange{Min: intPtr(0), Max: intPtr(1200)}, Location: []string{"Pankow", "Mitte", "Pankow"}, Space: &domain.IntRange{Min: intPtr(10), Max: intPtr(80)}}
	if err := filters.SaveEditable(t.Context(), user.ID, full); err != nil {
		t.Fatal(err)
	}

	var filterID string
	if err := db.pool.QueryRow(t.Context(), "SELECT id FROM filters WHERE user_id = $1 AND state = 'editable'", user.ID.String()).Scan(&filterID); err != nil {
		t.Fatal(err)
	}

	if got := readEditable(t, filters, user.ID); !got.Equal(full) || got.ID.String() != filterID || !slices.Equal(got.Location, []string{"Mitte", "Pankow"}) {
		t.Fatal("full filter did not round trip", got)
	}

	if err := filters.SaveActive(t.Context(), user.ID, full); err != nil {
		t.Fatal(err)
	}

	got := readEditable(t, filters, user.ID)
	*got.Rooms.Min = 9
	got.Location[0] = "Spandau"
	if !readEditable(t, filters, user.ID).Equal(full) || !readActive(t, filters, user.ID).Equal(full) {
		t.Fatal("read changed stored filters")
	}

	exact := domain.ApartmentFilter{Rooms: &domain.RoomFilter{Exact: new(2.5)}}
	if err := filters.SaveEditable(t.Context(), user.ID, exact); err != nil {
		t.Fatal(err)
	}

	if !readEditable(t, filters, user.ID).Equal(exact) || !readActive(t, filters, user.ID).Equal(full) {
		t.Fatal("saving an exact count lost the edit or changed the active filter")
	}

	partial := domain.ApartmentFilter{Rooms: &domain.RoomFilter{Max: intPtr(2)}, Price: &domain.IntRange{Min: intPtr(0)}, Space: &domain.IntRange{Max: intPtr(60)}}
	if err := filters.SaveEditable(t.Context(), user.ID, partial); err != nil {
		t.Fatal(err)
	}

	if !readEditable(t, filters, user.ID).Equal(partial) || !readActive(t, filters, user.ID).Equal(full) {
		t.Fatal("optional bounds or active filter changed")
	}

	if err := filters.SaveEditable(t.Context(), user.ID, domain.ApartmentFilter{}); err != nil {
		t.Fatal(err)
	}

	var savedID string
	if err := db.pool.QueryRow(t.Context(), "SELECT id FROM filters WHERE user_id = $1 AND state = 'editable'", user.ID.String()).Scan(&savedID); err != nil || savedID != filterID {
		t.Fatal("upsert replaced the filter UUID", savedID, err)
	}

	if !readEditable(t, filters, user.ID).Equal(domain.ApartmentFilter{}) {
		t.Fatal("cleared filter was not empty")
	}

	if f, err := filters.ReadActive(t.Context(), other.ID); !errors.Is(err, domain.ErrFilterNotFound) || !f.Equal(domain.ApartmentFilter{}) {
		t.Fatal("new user inherited an active filter", f, err)
	}

	if err := filters.SaveActive(t.Context(), other.ID, domain.ApartmentFilter{}); err != nil {
		t.Fatal(err)
	}

	if active := readActive(t, filters, other.ID); !active.Equal(domain.ApartmentFilter{}) {
		t.Fatal("empty active filter was confused with a missing filter")
	}

	messages := []domain.Message{{ID: uuid.MustParse("ffffffff-ffff-4fff-bfff-ffffffffffff"), Role: domain.RoleUser, Content: "  Hello'; DROP TABLE messages; --  "}, {ID: uuid.MustParse("00000000-0000-4000-8000-000000000001"), Role: domain.RoleAgent, Content: "Ответ\nAntwort"}}
	for i, message := range messages {
		if err := history.Append(t.Context(), user.ID, message); err != nil {
			t.Fatal(err)
		}

		if i == 0 {
			if err := history.Append(t.Context(), other.ID, domain.Message{Role: domain.RoleUser, Content: "Other user"}); err != nil {
				t.Fatal(err)
			}
		}
	}

	db.pool.Close()
	reopened, err := pgxpool.NewWithConfig(t.Context(), db.config.Copy())
	if err != nil {
		t.Fatal(err)
	}

	defer reopened.Close()
	users = NewPostgresUserRepository(reopened)
	filters = NewPostgresFilterRepository(reopened)
	history = NewPostgresConversationRepository(reopened)
	if got, err := users.GetByTelegramID(t.Context(), user.TelegramID); err != nil || got != user {
		t.Fatal("user was lost after reconnect", got, err)
	}

	if !readEditable(t, filters, user.ID).Equal(domain.ApartmentFilter{}) || !readActive(t, filters, user.ID).Equal(full) || !slices.Equal(readHistory(t, history, user.ID), messages) {
		t.Fatal("filters or history were lost after reconnect")
	}

	if messages := readHistory(t, history, other.ID); len(messages) != 1 || messages[0].Content != "Other user" {
		t.Fatal("user histories were mixed", messages)
	}
}

func TestPostgresRepositoryFailures(t *testing.T) {
	db := newPostgresTestDatabase(t)
	users := NewPostgresUserRepository(db.pool)
	filters := NewPostgresFilterRepository(db.pool)
	history := NewPostgresConversationRepository(db.pool)
	id := uuid.New()
	for _, write := range []func() error{
		func() error { return filters.SaveEditable(t.Context(), id, domain.ApartmentFilter{}) },
		func() error { return filters.SaveActive(t.Context(), id, domain.ApartmentFilter{}) },
		func() error {
			return history.Append(t.Context(), id, domain.Message{Role: domain.RoleUser, Content: "Hello"})
		},
	} {
		if err := write(); err == nil {
			t.Fatal("write without an owner was accepted")
		}
	}

	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	for _, write := range []func() error{
		func() error {
			_, err := users.RegisterTelegram(ctx, domain.User{ID: id, TelegramID: "42"})
			return err
		},
		func() error { return filters.SaveEditable(ctx, id, domain.ApartmentFilter{}) },
		func() error { return filters.SaveActive(ctx, id, domain.ApartmentFilter{}) },
		func() error { return history.Append(ctx, id, domain.Message{Role: domain.RoleUser, Content: "Hello"}) },
	} {
		if err := write(); !errors.Is(err, context.Canceled) {
			t.Fatal("canceled write error was lost", err)
		}
	}

	if _, err := users.GetByTelegramID(ctx, "42"); !errors.Is(err, context.Canceled) {
		t.Fatal("canceled user read error was lost", err)
	}

	if _, err := filters.ReadEditable(ctx, id); !errors.Is(err, context.Canceled) {
		t.Fatal("canceled editable read error was lost", err)
	}

	if _, err := filters.ReadActive(ctx, id); !errors.Is(err, context.Canceled) {
		t.Fatal("canceled active read error was lost", err)
	}

	if _, err := history.Read(ctx, id); !errors.Is(err, context.Canceled) {
		t.Fatal("canceled history read error was lost", err)
	}
}

func TestPostgresFilterConcurrentUpsert(t *testing.T) {
	db := newPostgresTestDatabase(t)
	id := uuid.New()
	if _, err := NewPostgresUserRepository(db.pool).RegisterTelegram(t.Context(), domain.User{ID: id, TelegramID: "42"}); err != nil {
		t.Fatal(err)
	}

	filters := NewPostgresFilterRepository(db.pool)
	var group sync.WaitGroup
	failures := make(chan error, 8)
	for range 8 {
		group.Go(func() {
			failures <- filters.SaveEditable(t.Context(), id, domain.ApartmentFilter{Price: &domain.IntRange{Max: intPtr(900)}})
		})
	}

	group.Wait()
	close(failures)
	for err := range failures {
		if err != nil {
			t.Fatal(err)
		}
	}

	var count int
	if err := db.pool.QueryRow(t.Context(), "SELECT count(*) FROM filters WHERE user_id = $1", id.String()).Scan(&count); err != nil || count != 1 {
		t.Fatal("concurrent upsert created duplicate filters", count, err)
	}
}

func TestPostgresTelegramRegistration(t *testing.T) {
	db := newPostgresTestDatabase(t)
	users := NewPostgresUserRepository(db.pool)
	var group sync.WaitGroup
	results := make(chan domain.User, 8)
	failures := make(chan error, 8)
	for range 8 {
		group.Go(func() {
			user, err := users.RegisterTelegram(t.Context(), domain.User{ID: uuid.New(), TelegramID: "12345678901"})
			results <- user
			failures <- err
		})
	}
	group.Wait()
	close(results)
	close(failures)
	for err := range failures {
		if err != nil {
			t.Fatal(err)
		}
	}

	var id uuid.UUID
	for user := range results {
		if id == uuid.Nil {
			id = user.ID
		}
		if user.ID != id || user.TelegramID != "12345678901" {
			t.Fatal("concurrent registration created different users", user)
		}
	}

	var count int
	var telegramID string
	if err := db.pool.QueryRow(t.Context(), "SELECT count(*), max(telegram_id) FROM users").Scan(&count, &telegramID); err != nil || count != 1 || telegramID != "12345678901" {
		t.Fatal("registration lost the Telegram ID", count, telegramID, err)
	}

	filters := NewPostgresFilterRepository(db.pool)
	if err := filters.SaveEditable(t.Context(), id, domain.ApartmentFilter{Price: &domain.IntRange{Max: intPtr(900)}}); err != nil {
		t.Fatal(err)
	}
	if err := NewPostgresConversationRepository(db.pool).Append(t.Context(), id, domain.Message{Role: domain.RoleUser, Content: "Hello"}); err != nil {
		t.Fatal(err)
	}

	pool, err := pgxpool.NewWithConfig(t.Context(), db.config.Copy())
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	resumed, err := NewPostgresUserRepository(pool).RegisterTelegram(t.Context(), domain.User{ID: uuid.New(), TelegramID: "12345678901"})
	if err != nil || resumed.ID != id {
		t.Fatal("registration did not resume the saved user", resumed, err)
	}
	if got, err := NewPostgresUserRepository(pool).GetByTelegramID(t.Context(), "12345678901"); err != nil || got != resumed {
		t.Fatal("identity lookup failed after reconnect", got, err)
	}
	if filter := readEditable(t, NewPostgresFilterRepository(pool), id); filter.Price == nil || *filter.Price.Max != 900 {
		t.Fatal("registration reset the filter")
	}
	if history := readHistory(t, NewPostgresConversationRepository(pool), id); len(history) != 1 {
		t.Fatal("registration reset history")
	}
	if _, err := users.GetByTelegramID(t.Context(), "missing"); !errors.Is(err, domain.ErrUserNotFound) {
		t.Fatal("missing Telegram user was accepted", err)
	}
}

func TestPostgresHistoryLimitAndRetention(t *testing.T) {
	db := newPostgresTestDatabase(t)
	history := NewPostgresConversationRepository(db.pool)
	user := domain.User{ID: uuid.New(), TelegramID: "42"}
	if _, err := NewPostgresUserRepository(db.pool).RegisterTelegram(t.Context(), user); err != nil {
		t.Fatal(err)
	}

	for i := range historyLimit + 5 {
		message := domain.Message{ID: uuid.New(), Role: domain.RoleUser, Content: strconv.Itoa(i)}
		if err := history.Append(t.Context(), user.ID, message); err != nil {
			t.Fatal(err)
		}
	}

	messages := readHistory(t, history, user.ID)
	if len(messages) != historyLimit || messages[0].Content != "5" || messages[historyLimit-1].Content != strconv.Itoa(historyLimit+4) {
		t.Fatal("history is not the last messages in order", messages)
	}

	if _, err := db.pool.Exec(t.Context(), "UPDATE messages SET created_at = now() - interval '32 days' WHERE content <> '34'"); err != nil {
		t.Fatal(err)
	}
	if err := history.Append(t.Context(), user.ID, domain.Message{ID: uuid.New(), Role: domain.RoleUser, Content: "new"}); err != nil {
		t.Fatal(err)
	}

	messages = readHistory(t, history, user.ID)
	if len(messages) != 2 || messages[0].Content != "34" || messages[1].Content != "new" {
		t.Fatal("old messages were not deleted", messages)
	}
}

func TestPostgresUnblockTelegram(t *testing.T) {
	db := newPostgresTestDatabase(t)
	users := NewPostgresUserRepository(db.pool)
	delivery := NewPostgresNotificationDelivery(db.pool)
	if _, err := users.RegisterTelegram(t.Context(), domain.User{ID: uuid.New(), TelegramID: "42"}); err != nil {
		t.Fatal(err)
	}

	before, err := delivery.TelegramRecipient(t.Context(), "42")
	if err != nil {
		t.Fatal(err)
	}
	if err := delivery.BlockTelegram(t.Context(), "42", before.Epoch); err != nil {
		t.Fatal(err)
	}

	// Two calls change the state only once.
	for range 2 {
		if err := users.UnblockTelegram(t.Context(), "42"); err != nil {
			t.Fatal(err)
		}
	}

	after, err := delivery.TelegramRecipient(t.Context(), "42")
	if err != nil || after.Blocked || after.Epoch != before.Epoch+1 {
		t.Fatal("user was not unblocked", after, err)
	}
}
