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

	"apartbot/internal/adapters/covivio"
	"apartbot/internal/domain"
	"apartbot/internal/repository"
	"apartbot/internal/service"
	"apartbot/internal/websource"
)

func recordedCovivioFlats(t *testing.T) []domain.WebOffer {
	t.Helper()
	data, err := os.ReadFile("../adapters/covivio/testdata/search.json")
	if err != nil {
		t.Fatal(err)
	}

	var outer struct {
		Data string `json:"data"`
	}
	var inner struct {
		Objects []json.RawMessage `json:"objects"`
	}
	if err := json.Unmarshal(data, &outer); err != nil || json.Unmarshal([]byte(outer.Data), &inner) != nil {
		t.Fatal("bad fixture", err)
	}

	var offers []domain.WebOffer
	for _, raw := range inner.Objects {
		var item struct {
			ID        json.Number `json:"id"`
			Objektart string      `json:"objektart"`
			Ort       string      `json:"ort"`
		}
		if err := json.Unmarshal(raw, &item); err != nil {
			t.Fatal(err)
		}

		if item.Objektart == "wohnung" && item.Ort == "Berlin" {
			offers = append(offers, domain.WebOffer{Key: item.ID.String(), Payload: raw})
		}
	}

	return offers
}

func runOneCovivioCheck(t *testing.T, pool *pgxpool.Pool, offers []domain.WebOffer) {
	t.Helper()
	parsers := map[string]service.ListingParser{covivio.Name: covivio.Parser{}}
	pipeline := sourcePipeline{
		listings: service.NewListingProcessor(repository.NewPostgresListingRepository(pool), parsers, rand.Reader),
		matching: service.NewMatchingProcessor(repository.NewPostgresMatchingRepository(pool), rand.Reader),
	}
	poller := websource.NewPoller(covivio.Name, recordedFetcher{offers: offers}, repository.NewPostgresWebSourceRepository(pool), pipeline)

	// The first check runs at once; the context ends during the wait after it.
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	if err := poller.Run(ctx); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal(err)
	}
}

func TestCovivioOffersAreSentOnceAcrossRestarts(t *testing.T) {
	pool, err := pgxpool.New(t.Context(), testDatabaseURL(t))
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()

	user, err := repository.NewPostgresUserRepository(pool).RegisterTelegram(t.Context(), domain.User{ID: uuid.New(), TelegramID: "43"})
	if err != nil {
		t.Fatal(err)
	}

	filter := domain.ApartmentFilter{Location: []string{"Köpenick"}, NotificationLanguage: "de"}
	if err := repository.NewPostgresFilterRepository(pool).SaveActive(t.Context(), user.ID, filter); err != nil {
		t.Fatal(err)
	}

	offers := recordedCovivioFlats(t)
	if len(offers) != 10 {
		t.Fatalf("fixture has %d Berlin flats, want 10", len(offers))
	}

	runOneCovivioCheck(t, pool, offers)
	runOneCovivioCheck(t, pool, offers)

	var messages, notifications int
	var text string
	if err := pool.QueryRow(t.Context(), "SELECT count(*) FROM source_messages WHERE account_id = 0 AND source = 'covivio'").Scan(&messages); err != nil || messages != len(offers) {
		t.Fatal("offers saved again after restart", messages, err)
	}

	// Stellingdamm 7 and 8a (12555) are in Köpenick.
	if err := pool.QueryRow(t.Context(), "SELECT count(*), max(text) FROM listing_notifications WHERE user_id = $1", user.ID).Scan(&notifications, &text); err != nil || notifications != 2 {
		t.Fatal("wrong notifications", notifications, err)
	}

	if !strings.Contains(text, "Stellingdamm") || !strings.HasSuffix(text, "\n\n🏢 Quelle: Covivio") {
		t.Fatalf("wrong notification text: %q", text)
	}
}
