package app

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"apartbot/internal/adapters/berlinovo"
	"apartbot/internal/domain"
	"apartbot/internal/repository"
	"apartbot/internal/service"
	"apartbot/internal/websource"
)

func TestBerlinovoOffersAreSentOnceAcrossRestarts(t *testing.T) {
	pool, err := pgxpool.New(t.Context(), testDatabaseURL(t))
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()

	user, err := repository.NewPostgresUserRepository(pool).RegisterTelegram(t.Context(), domain.User{ID: uuid.New(), TelegramID: "44"})
	if err != nil {
		t.Fatal(err)
	}

	filter := domain.ApartmentFilter{Location: []string{"Köpenick"}, NotificationLanguage: "de"}
	if err := repository.NewPostgresFilterRepository(pool).SaveActive(t.Context(), user.ID, filter); err != nil {
		t.Fatal(err)
	}

	data, err := os.ReadFile("../adapters/berlinovo/testdata/apartments.json")
	if err != nil {
		t.Fatal(err)
	}

	var flats []json.RawMessage
	if err := json.Unmarshal(data, &flats); err != nil {
		t.Fatal(err)
	}

	var offers []domain.WebOffer
	for _, raw := range flats {
		var item struct {
			URL string `json:"url"`
		}
		if err := json.Unmarshal(raw, &item); err != nil {
			t.Fatal(err)
		}

		offers = append(offers, domain.WebOffer{Key: item.URL, Payload: raw})
	}

	for range 2 {
		pipeline := sourcePipeline{
			listings: service.NewListingProcessor(repository.NewPostgresListingRepository(pool), map[string]service.ListingParser{berlinovo.Name: berlinovo.Parser{}}, rand.Reader),
			matching: service.NewMatchingProcessor(repository.NewPostgresMatchingRepository(pool), rand.Reader),
		}
		poller := websource.NewPoller(berlinovo.Name, recordedFetcher{offers: offers}, repository.NewPostgresWebSourceRepository(pool), pipeline)

		// The first check runs at once; the context ends during the wait after it.
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		err := poller.Run(ctx)
		cancel()
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatal(err)
		}
	}

	var messages, notifications int
	var text string
	if err := pool.QueryRow(t.Context(), "SELECT count(*) FROM source_messages WHERE account_id = 0 AND source = 'berlinovo'").Scan(&messages); err != nil || messages != len(offers) {
		t.Fatal("offers saved again after restart", messages, err)
	}

	// Only Musterring 13 (12559) is in Köpenick.
	if err := pool.QueryRow(t.Context(), "SELECT count(*), max(text) FROM listing_notifications WHERE user_id = $1", user.ID).Scan(&notifications, &text); err != nil || notifications != 1 {
		t.Fatal("wrong notifications", notifications, err)
	}

	if !strings.Contains(text, "Musterring 13") || !strings.HasSuffix(text, "\n\n🏢 Quelle: berlinovo") {
		t.Fatalf("wrong notification text: %q", text)
	}
}
