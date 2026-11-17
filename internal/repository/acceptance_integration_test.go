package repository

import (
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"apartbot/internal/adapters/berlinflats"
	"apartbot/internal/domain"
	"apartbot/internal/service"
)

type acceptanceSenderStub struct {
	texts []string
}

func (s *acceptanceSenderStub) SendNotification(ctx context.Context, recipient string, prepare func(context.Context) (service.NotificationMessage, error)) (int, error) {
	if recipient != "7" {
		return 0, fmt.Errorf("acceptance report reached another recipient")
	}
	message, err := prepare(ctx)
	if err != nil {
		return 0, err
	}
	s.texts = append(s.texts, message.Text)
	return len(s.texts), nil
}

func saveAcceptanceMessage(t *testing.T, db *postgresTestDatabase, number int, price int, payload []byte) domain.SourceMessage {
	t.Helper()
	message := domain.SourceMessage{ID: uuid.New(), AccountID: 7, Source: "channel:42", MessageID: number, SentAt: time.Now(), Payload: payload,
		Text: fmt.Sprintf("Long term: 2.5 rooms for €%d flat offering at Prenzlauer Berg, Berlin. https://www.immobilienscout24.de/expose/123", price)}
	if err := NewPostgresSourceRepository(db.pool).SaveMessage(t.Context(), message); err != nil {
		t.Fatal(err)
	}
	return message
}

func TestAcceptancePipelineAndDeliveryArePrivate(t *testing.T) {
	db := newPostgresTestDatabase(t)
	owner := saveMatchingSubscription(t, db, "7", "active", domain.ApartmentFilter{Rooms: &domain.RoomFilter{Min: intPtr(2), Max: intPtr(3)},
		Price: &domain.IntRange{Max: intPtr(1000)}, Space: &domain.IntRange{Min: intPtr(80), Max: intPtr(80)}, Location: []string{"Prenzlauer Berg"}})
	saveMatchingSubscription(t, db, "42", "active", domain.ApartmentFilter{})
	preview := []byte(`{"Media":{"Webpage":{"URL":"https://www.immobilienscout24.de/expose/123","Description":"2.5 Zimmer - 70 qm"}}}`)
	saveAcceptanceMessage(t, db, 1, 950, preview)
	saveAcceptanceMessage(t, db, 2, 1100, preview)
	saveAcceptanceMessage(t, db, 3, 950, []byte(`{}`))
	unknown := saveAcceptanceMessage(t, db, 4, 950, []byte(`{}`))
	control := saveAcceptanceMessage(t, db, 5, 950, []byte(`{}`))
	if _, err := db.pool.Exec(t.Context(), "UPDATE source_messages SET text = 'Unknown text' WHERE id = $1", unknown.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.pool.Exec(t.Context(), "UPDATE source_messages SET text = 'Rental period: long term' WHERE id = $1", control.ID); err != nil {
		t.Fatal(err)
	}
	processor := service.NewAcceptanceProcessor(NewPostgresAcceptanceRepository(db.pool), berlinflats.Parser{}, rand.Reader)
	if err := processor.Process(t.Context(), 7, "channel:42"); err != nil {
		t.Fatal(err)
	}
	var total, owners, production int
	if err := db.pool.QueryRow(t.Context(), `SELECT count(*), count(*) FILTER (WHERE user_id = $1), count(*) FILTER (WHERE kind = 'listing')
		FROM listing_notifications`, owner.ID).Scan(&total, &owners, &production); err != nil || total != 5 || owners != 5 || production != 0 {
		t.Fatal("test data escaped its private recipient or copies were lost", total, owners, production, err)
	}
	rows, err := db.pool.Query(t.Context(), "SELECT acceptance_status, acceptance_reason FROM listing_notifications ORDER BY created_at")
	if err != nil {
		t.Fatal(err)
	}
	var outcomes []string
	for rows.Next() {
		var status, reason string
		if err := rows.Scan(&status, &reason); err != nil {
			t.Fatal(err)
		}
		outcomes = append(outcomes, status+":"+reason)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	rows.Close()
	want := "matched:,not_matched:price,matched:,parse_error:unknown_format,ignored:not_listing"
	if strings.Join(outcomes, ",") != want {
		t.Fatal("wrong report outcomes", outcomes)
	}
	if err := processor.Process(t.Context(), 7, "channel:42"); err != nil || notificationCount(t, db) != 5 {
		t.Fatal("restart duplicated a report", err)
	}
	sender := &acceptanceSenderStub{}
	delivery := service.NewNotificationDelivery(NewPostgresNotificationDelivery(db.pool), sender, rand.Reader)
	for range 5 {
		if worked, err := delivery.ProcessOne(t.Context()); err != nil || !worked {
			t.Fatal("report was not delivered", worked, err)
		}
	}
	if len(sender.texts) != 5 || !strings.Contains(sender.texts[0], "matched") || !strings.Contains(sender.texts[0], "Цена: €950") || strings.Contains(sender.texts[0], "Площадь") {
		t.Fatal("real listing details or report delivery were lost", sender.texts)
	}
	var sent int
	if err := db.pool.QueryRow(t.Context(), "SELECT count(*) FROM listing_notifications WHERE status = 'sent' AND telegram_message_id > 0").Scan(&sent); err != nil || sent != 5 {
		t.Fatal("delivery did not save report message IDs", sent, err)
	}
}

func TestAcceptanceRollbackAndCurrentInvalidFilter(t *testing.T) {
	db := newPostgresTestDatabase(t)
	owner := saveMatchingSubscription(t, db, "7", "active", domain.ApartmentFilter{})
	saveAcceptanceMessage(t, db, 1, 950, []byte(`{}`))
	saveAcceptanceMessage(t, db, 2, 950, []byte(`{}`))
	store := NewPostgresAcceptanceRepository(db.pool)
	processor := service.NewAcceptanceProcessor(store, berlinflats.Parser{}, bytes.NewReader(make([]byte, 48)))
	if err := processor.Process(t.Context(), 7, "channel:42"); !errors.Is(err, io.EOF) || notificationCount(t, db) != 0 {
		t.Fatal("failed batch left partial reports", err)
	}
	var count int
	if err := db.pool.QueryRow(t.Context(), "SELECT count(*) FROM listing_parse_results").Scan(&count); err != nil || count != 0 {
		t.Fatal("failed batch left partial parse results", count, err)
	}
	processor = service.NewAcceptanceProcessor(store, berlinflats.Parser{}, rand.Reader)
	if err := processor.Process(t.Context(), 7, "channel:42"); err != nil {
		t.Fatal(err)
	}
	if err := NewPostgresFilterRepository(db.pool).SaveActive(t.Context(), owner.ID, domain.ApartmentFilter{Rooms: &domain.RoomFilter{Min: intPtr(2), Max: intPtr(2)}}); err != nil {
		t.Fatal(err)
	}
	sender := &acceptanceSenderStub{}
	if _, err := service.NewNotificationDelivery(NewPostgresNotificationDelivery(db.pool), sender, rand.Reader).ProcessOne(t.Context()); err != nil || len(sender.texts) != 1 || !strings.Contains(sender.texts[0], "invalid_filter") {
		t.Fatal("invalid filter prevented a diagnostic report", err, sender.texts)
	}
	if _, err := db.pool.Exec(t.Context(), "UPDATE source_messages SET sent_at = now() - interval '2 months'"); err != nil {
		t.Fatal(err)
	}
	if err := NewPostgresSourceRepository(db.pool).PruneExpired(t.Context(), 7, "channel:42", time.Now()); err != nil || notificationCount(t, db) != 0 {
		t.Fatal("reports outlived source retention", err)
	}
}
