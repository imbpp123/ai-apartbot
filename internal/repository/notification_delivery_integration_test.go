package repository

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"apartbot/internal/domain"
	"apartbot/internal/service"
)

type deliverySenderStub struct {
	calls        int
	text         string
	err          error
	before       func()
	afterPrepare func()
}

func (s *deliverySenderStub) SendNotification(ctx context.Context, _ string, prepare func(context.Context) (service.NotificationMessage, error)) (int, error) {
	if s.before != nil {
		s.before()
	}
	message, err := prepare(ctx)
	if err != nil {
		return 0, err
	}
	s.calls++
	s.text = message.Text
	if s.afterPrepare != nil {
		s.afterPrepare()
	}
	return 77, s.err
}

func TestDeliveryForbiddenAfterResumeDoesNotBlockAgain(t *testing.T) {
	_, store, user := deliveryDatabaseFixture(t)
	sender := &deliverySenderStub{err: &service.DeliveryError{Code: "forbidden"}}
	sender.afterPrepare = func() {
		if _, err := NewPostgresUserRepository(store.db).RegisterTelegram(t.Context(), domain.User{ID: uuid.New(), TelegramID: user.TelegramID}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := service.NewNotificationDelivery(store, sender, rand.Reader).ProcessOne(t.Context()); err != nil {
		t.Fatal(err)
	}
	recipient, err := store.TelegramRecipient(t.Context(), user.TelegramID)
	if err != nil || recipient.Blocked || recipient.Epoch != 1 {
		t.Fatal("old send error blocked a resumed recipient", recipient, err)
	}
}

func deliveryDatabaseFixture(t *testing.T) (*postgresTestDatabase, *PostgresNotificationDelivery, domain.User) {
	t.Helper()
	db := newPostgresTestDatabase(t)
	user := saveMatchingSubscription(t, db, "42", "active", domain.ApartmentFilter{NotificationLanguage: "ru"})
	saveMatchingListing(t, db, 1, time.Now(), "https://example.com/1")
	if err := service.NewMatchingProcessor(NewPostgresMatchingRepository(db.pool), rand.Reader).Process(t.Context(), 7, "user:42"); err != nil {
		t.Fatal(err)
	}
	return db, NewPostgresNotificationDelivery(db.pool), user
}

func readDeliveryStatus(t *testing.T, db *postgresTestDatabase) (string, int, string) {
	t.Helper()
	var status, code string
	var attempts int
	if err := db.pool.QueryRow(t.Context(), "SELECT status, attempts, last_error_code FROM listing_notifications").Scan(&status, &attempts, &code); err != nil {
		t.Fatal(err)
	}
	return status, attempts, code
}

func TestNotificationDeliveryPersistsSuccess(t *testing.T) {
	db, store, user := deliveryDatabaseFixture(t)
	sender := &deliverySenderStub{before: func() {
		if _, err := db.pool.Exec(t.Context(), "UPDATE listings SET price_eur = 1300"); err != nil {
			t.Fatal(err)
		}
		if err := NewPostgresFilterRepository(db.pool).SaveActive(t.Context(), user.ID, domain.ApartmentFilter{NotificationLanguage: "de"}); err != nil {
			t.Fatal(err)
		}
	}}
	processor := service.NewNotificationDelivery(store, sender, rand.Reader)
	if worked, err := processor.ProcessOne(t.Context()); err != nil || !worked || sender.calls != 1 || !strings.HasPrefix(sender.text, "🏠 2.5 Zi. · €1300\n") {
		t.Fatal("delivery did not refresh current content", worked, err, sender.text)
	}
	status, attempts, code := readDeliveryStatus(t, db)
	if status != "sent" || attempts != 1 || code != "" {
		t.Fatal("wrong delivery state", status, attempts, code)
	}
	var messageID int
	var sent *time.Time
	var token *uuid.UUID
	var language, text string
	if err := db.pool.QueryRow(t.Context(), `SELECT telegram_message_id, sent_at, claim_token, filter_snapshot->>'language', text
		FROM listing_notifications`).Scan(&messageID, &sent, &token, &language, &text); err != nil || messageID != 77 || sent == nil || token != nil || language != "de" || text != sender.text {
		t.Fatal("sent metadata or snapshot was lost", err)
	}
	if worked, err := processor.ProcessOne(t.Context()); worked || err != nil || sender.calls != 1 {
		t.Fatal("sent notification was delivered again", worked, err)
	}
}

func TestNotificationDeliveryIgnoresStoredArea(t *testing.T) {
	for _, mode := range []string{"unknown", "below minimum", "invalid area range"} {
		t.Run(mode, func(t *testing.T) {
			db, store, user := deliveryDatabaseFixture(t)
			filter := domain.ApartmentFilter{Space: &domain.IntRange{Min: intPtr(65)}}
			if mode == "invalid area range" {
				filter.Space.Max = intPtr(65)
			}
			if err := NewPostgresFilterRepository(db.pool).SaveActive(t.Context(), user.ID, filter); err != nil {
				t.Fatal(err)
			}
			if mode != "unknown" {
				if _, err := db.pool.Exec(t.Context(), "UPDATE listings SET area = 45.5"); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := db.pool.Exec(t.Context(), "UPDATE listing_notifications SET text = 'Old notification: Area 65'"); err != nil {
				t.Fatal(err)
			}
			sender := &deliverySenderStub{}
			if _, err := service.NewNotificationDelivery(store, sender, rand.Reader).ProcessOne(t.Context()); err != nil || sender.calls != 1 || strings.Contains(sender.text, "Area") || strings.Contains(sender.text, "Old notification") {
				t.Fatal("area affected delivery or appeared in the text", err, sender.text)
			}
			status, _, _ := readDeliveryStatus(t, db)
			if status != "sent" {
				t.Fatal("notification was not marked sent", status)
			}
			var spaceMin int
			var hasSnapshotArea bool
			if err := db.pool.QueryRow(t.Context(), `SELECT f.space_min, n.filter_snapshot->'conditions' ? 'space'
				FROM filters f JOIN listing_notifications n ON n.user_id = f.user_id WHERE f.state = 'active'`).Scan(&spaceMin, &hasSnapshotArea); err != nil || spaceMin != 65 || hasSnapshotArea {
				t.Fatal("stored bounds were lost or exposed in the snapshot", err, spaceMin, hasSnapshotArea)
			}
		})
	}
}

func TestNotificationDeliveryCancelsChangedConditions(t *testing.T) {
	for _, mode := range []string{"filter", "exact rooms", "review", "URL", "no filter", "blocked", "source age", "recipient removed"} {
		t.Run(mode, func(t *testing.T) {
			db, store, user := deliveryDatabaseFixture(t)
			sender := &deliverySenderStub{before: func() {
				var query string
				switch mode {
				case "filter":
					query = "UPDATE filters SET price_max = 1199 WHERE state = 'active'"
				case "exact rooms":
					query = "UPDATE filters SET rooms_exact = 2 WHERE state = 'active'"
				case "review":
					query = "UPDATE listing_parse_results SET status = 'review', reason_code = 'conflict', reason = 'conflict'"
				case "URL":
					query = "UPDATE listings SET url = 'https://example.com/2'"
				case "no filter":
					query = "DELETE FROM filters WHERE state = 'active'"
				case "blocked":
					if err := store.BlockTelegram(t.Context(), user.TelegramID, 0); err != nil {
						t.Fatal(err)
					}
					return
				case "source age":
					query = "UPDATE source_messages SET sent_at = now() - interval '6 minutes'"
				case "recipient removed":
					query = "UPDATE users SET telegram_id = NULL"
				}
				if _, err := db.pool.Exec(t.Context(), query); err != nil {
					t.Fatal(err)
				}
			}}
			if _, err := service.NewNotificationDelivery(store, sender, rand.Reader).ProcessOne(t.Context()); err != nil || sender.calls != 0 {
				t.Fatal("invalid notification was sent", err)
			}
			status, attempts, _ := readDeliveryStatus(t, db)
			want := "cancelled"
			if mode == "source age" {
				want = "expired"
			}
			if status != want || attempts != 0 {
				t.Fatal("wrong cancellation state", status, attempts)
			}
		})
	}
}

func TestNotificationDeliveryRetriesAndBlocksRecipients(t *testing.T) {
	for _, code := range []string{"temporary", "rate_limited", "forbidden"} {
		t.Run(code, func(t *testing.T) {
			db, store, user := deliveryDatabaseFixture(t)
			sender := &deliverySenderStub{err: &service.DeliveryError{Code: code, RetryAfter: time.Second}}
			processor := service.NewNotificationDelivery(store, sender, rand.Reader)
			if _, err := processor.ProcessOne(t.Context()); err != nil {
				t.Fatal(err)
			}
			if code == "forbidden" {
				recipient, err := store.TelegramRecipient(t.Context(), user.TelegramID)
				if err != nil || !recipient.Blocked {
					t.Fatal("blocked recipient was not saved", recipient, err)
				}
				if _, err := NewPostgresUserRepository(db.pool).RegisterTelegram(t.Context(), domain.User{ID: uuid.New(), TelegramID: user.TelegramID}); err != nil {
					t.Fatal(err)
				}
				if err := store.BlockTelegram(t.Context(), user.TelegramID, recipient.Epoch); err != nil {
					t.Fatal(err)
				}
				after, err := store.TelegramRecipient(t.Context(), user.TelegramID)
				if err != nil || after.Blocked || after.Epoch != recipient.Epoch+1 {
					t.Fatal("stale error blocked a resumed recipient", after, err)
				}
				return
			}
			if worked, err := processor.ProcessOne(t.Context()); worked || err != nil || sender.calls != 1 {
				t.Fatal("retry delay was ignored", worked, err)
			}
			for range domain.MaxDeliveryAttempts - 1 {
				if _, err := db.pool.Exec(t.Context(), "UPDATE listing_notifications SET next_attempt_at = now() - interval '1 second'"); err != nil {
					t.Fatal(err)
				}
				if _, err := processor.ProcessOne(t.Context()); err != nil {
					t.Fatal(err)
				}
			}
			status, attempts, _ := readDeliveryStatus(t, db)
			if status != "failed" || attempts != domain.MaxDeliveryAttempts || sender.calls != domain.MaxDeliveryAttempts {
				t.Fatal("attempt limit was not enforced", status, attempts, sender.calls)
			}
		})
	}
}

func TestDeliveryClaimRecoveryAndFencing(t *testing.T) {
	db, store, _ := deliveryDatabaseFixture(t)
	now := time.Now().UTC()
	first, err := store.Claim(t.Context(), uuid.New(), now, now.Add(time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.Claim(t.Context(), uuid.New(), now, now.Add(time.Minute)); !errors.Is(err, domain.ErrNoNotification) {
		t.Fatal("active claim was taken twice", err)
	}
	if _, err := db.pool.Exec(t.Context(), "UPDATE listing_notifications SET lease_until = now() - interval '1 second'"); err != nil {
		t.Fatal(err)
	}
	second, err := store.Claim(t.Context(), uuid.New(), time.Now(), time.Now().Add(time.Minute))
	if err != nil || first.ID != second.ID || first.ClaimToken == second.ClaimToken {
		t.Fatal("expired claim was not recovered", second, err)
	}
	if err := store.Finish(t.Context(), first, domain.DeliveryResult{Status: "failed"}); !errors.Is(err, domain.ErrDeliveryLost) {
		t.Fatal("old worker changed a new claim", err)
	}
	if _, err := store.Prepare(t.Context(), first, time.Now(), time.Now().Add(time.Minute), func(domain.DeliveryState) (domain.Notification, error) {
		t.Fatal("old worker reached preparation")
		return domain.Notification{}, nil
	}); !errors.Is(err, domain.ErrDeliveryLost) {
		t.Fatal("old worker was allowed to send", err)
	}
	failure := errors.New("preparation failed")
	if _, err := store.Prepare(t.Context(), second, time.Now(), time.Now().Add(time.Minute), func(domain.DeliveryState) (domain.Notification, error) {
		return domain.Notification{}, failure
	}); !errors.Is(err, failure) {
		t.Fatal("callback error was lost", err)
	}
	status, attempts, _ := readDeliveryStatus(t, db)
	if status != "sending" || attempts != 0 {
		t.Fatal("failed preparation consumed an attempt", status, attempts)
	}
}

func TestDeliveryConcurrentClaimsAndExpiry(t *testing.T) {
	db, store, _ := deliveryDatabaseFixture(t)
	var group sync.WaitGroup
	results := make(chan error, 8)
	for range 8 {
		group.Go(func() {
			_, err := store.Claim(t.Context(), uuid.New(), time.Now(), time.Now().Add(time.Minute))
			results <- err
		})
	}
	group.Wait()
	close(results)
	claimed := 0
	for err := range results {
		if err == nil {
			claimed++
		} else if !errors.Is(err, domain.ErrNoNotification) {
			t.Fatal(err)
		}
	}
	if claimed != 1 {
		t.Fatal("concurrent claim count", claimed)
	}
	if _, err := db.pool.Exec(t.Context(), "UPDATE listing_notifications SET expires_at = created_at, lease_until = created_at"); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Claim(t.Context(), uuid.New(), time.Now(), time.Now().Add(time.Minute)); !errors.Is(err, domain.ErrNoNotification) {
		t.Fatal("expired notification was claimed", err)
	}
	if expired, failed, err := store.CloseStale(t.Context(), time.Now()); err != nil || expired != 1 || failed != 0 {
		t.Fatal("wrong stale count", expired, failed, err)
	}
	status, _, _ := readDeliveryStatus(t, db)
	if status != "expired" {
		t.Fatal("expired row was not finalized", status)
	}
}

func TestDeliveryClaimsEarliestExpiryAndClosesExhaustedLease(t *testing.T) {
	db, store, _ := deliveryDatabaseFixture(t)
	saveMatchingListing(t, db, 2, time.Now(), "https://example.com/2")
	if err := service.NewMatchingProcessor(NewPostgresMatchingRepository(db.pool), rand.Reader).Process(t.Context(), 7, "user:42"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.pool.Exec(t.Context(), `UPDATE listing_notifications SET expires_at = created_at +
		CASE WHEN url = 'https://example.com/2' THEN interval '2 minutes' ELSE interval '3 minutes' END`); err != nil {
		t.Fatal(err)
	}
	claim, err := store.Claim(t.Context(), uuid.New(), time.Now(), time.Now().Add(time.Minute))
	if err != nil || claim.URL != "https://example.com/2" {
		t.Fatal("wrong delivery order", claim, err)
	}
	if _, err := db.pool.Exec(t.Context(), `UPDATE listing_notifications SET attempts = $2, lease_until = now() - interval '1 second' WHERE id = $1`, claim.ID, domain.MaxDeliveryAttempts); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Claim(t.Context(), uuid.New(), time.Now(), time.Now().Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	if expired, failed, err := store.CloseStale(t.Context(), time.Now()); err != nil || expired != 0 || failed != 1 {
		t.Fatal("wrong stale count", expired, failed, err)
	}
	var status, code string
	if err := db.pool.QueryRow(t.Context(), "SELECT status, last_error_code FROM listing_notifications WHERE id = $1", claim.ID).Scan(&status, &code); err != nil || status != "failed" || code != "attempts_exhausted" {
		t.Fatal("exhausted orphaned attempt was sent again", status, code, err)
	}
}

func TestNotificationDeliveryIgnoresDailyMessageLimit(t *testing.T) {
	db, store, user := deliveryDatabaseFixture(t)
	usage := NewPostgresUsageRepository(db.pool)
	limits := domain.UsageLimits{User: 1, Global: 1}
	for range 3 {
		if _, err := usage.Reserve(t.Context(), user.ID, time.Now(), limits); err != nil {
			t.Fatal(err)
		}
	}

	sender := &deliverySenderStub{}
	if worked, err := service.NewNotificationDelivery(store, sender, rand.Reader).ProcessOne(t.Context()); err != nil || !worked || sender.calls != 1 {
		t.Fatal("limited user did not get the listing notification", worked, err)
	}

	if status, _, _ := readDeliveryStatus(t, db); status != "sent" {
		t.Fatal("wrong delivery state", status)
	}
}

func TestDeliveryServesOtherUsersDuringLongQueue(t *testing.T) {
	db, store, first := deliveryDatabaseFixture(t)
	second := saveMatchingSubscription(t, db, "43", "active", domain.ApartmentFilter{})
	for id := 2; id <= 4; id++ {
		saveMatchingListing(t, db, id, time.Now(), fmt.Sprintf("https://example.com/%d", id))
	}
	if err := service.NewMatchingProcessor(NewPostgresMatchingRepository(db.pool), rand.Reader).Process(t.Context(), 7, "user:42"); err != nil {
		t.Fatal(err)
	}

	users := map[uuid.UUID]int{}
	for range 2 {
		claim, err := store.Claim(t.Context(), uuid.New(), time.Now(), time.Now().Add(time.Minute))
		if err != nil {
			t.Fatal(err)
		}
		users[claim.UserID]++
	}
	if users[first.ID] != 1 || users[second.ID] != 1 {
		t.Fatal("one user took all workers", users)
	}
	if _, err := store.Claim(t.Context(), uuid.New(), time.Now(), time.Now().Add(time.Minute)); !errors.Is(err, domain.ErrNoNotification) {
		t.Fatal("a user got two parallel notifications", err)
	}
}

func TestUnsentNotificationIsQueuedAgain(t *testing.T) {
	for _, status := range []string{"expired", "failed", "cancelled", "sent"} {
		t.Run(status, func(t *testing.T) {
			db, _, _ := deliveryDatabaseFixture(t)
			if _, err := db.pool.Exec(t.Context(), `UPDATE listing_notifications SET status = $1, attempts = 4, last_error_code = 'old',
				sent_at = now(), telegram_message_id = 1`, status); err != nil {
				t.Fatal(err)
			}

			saveMatchingListing(t, db, 2, time.Now(), readNotificationURL(t, db))
			if err := service.NewMatchingProcessor(NewPostgresMatchingRepository(db.pool), rand.Reader).Process(t.Context(), 7, "user:42"); err != nil {
				t.Fatal(err)
			}

			got, attempts, code := readDeliveryStatus(t, db)
			if status == "sent" {
				if got != "sent" || attempts != 4 {
					t.Fatal("sent notification was queued again", got, attempts)
				}
				return
			}
			if got != "pending" || attempts != 0 || code != "" {
				t.Fatal("unsent notification was not queued again", got, attempts, code)
			}
		})
	}
}

func readNotificationURL(t *testing.T, db *postgresTestDatabase) string {
	t.Helper()
	var url string
	if err := db.pool.QueryRow(t.Context(), "SELECT url FROM listing_notifications").Scan(&url); err != nil {
		t.Fatal(err)
	}

	return url
}

func TestDeleteOldNotificationsKeepsListings(t *testing.T) {
	db := newPostgresTestDatabase(t)
	user := saveMatchingSubscription(t, db, "42", "active", domain.ApartmentFilter{})
	now := time.Now()
	for i, age := range []time.Duration{40 * 24 * time.Hour, time.Hour} {
		url := fmt.Sprintf("https://example.com/%d", i)
		result := saveMatchingListing(t, db, i+1, now, url)
		createdAt := now.Add(-age)
		if _, err := db.pool.Exec(t.Context(), `INSERT INTO listing_notifications
			(id, user_id, listing_id, telegram_id, url, filter_snapshot, text, created_at, expires_at, status)
			VALUES ($1, $2, $3, '42', $4, '{}', 'Flat', $5, $5, 'expired')`,
			uuid.New(), user.ID, result.Listing.ID, url, createdAt); err != nil {
			t.Fatal(err)
		}
	}

	if err := NewPostgresNotificationDelivery(db.pool).DeleteOld(t.Context()); err != nil {
		t.Fatal(err)
	}

	var url string
	if err := db.pool.QueryRow(t.Context(), "SELECT url FROM listing_notifications").Scan(&url); err != nil || url != "https://example.com/1" || notificationCount(t, db) != 1 {
		t.Fatal("wrong notifications after cleanup", url, err)
	}

	var listings int
	if err := db.pool.QueryRow(t.Context(), "SELECT count(*) FROM listings").Scan(&listings); err != nil || listings != 2 {
		t.Fatal("notification cleanup deleted listings", listings, err)
	}
}
