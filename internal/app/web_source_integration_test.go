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

	"apartbot/internal/adapters/stadtundland"
	"apartbot/internal/domain"
	"apartbot/internal/repository"
	"apartbot/internal/service"
	"apartbot/internal/websource"
)

type recordedFetcher struct {
	offers []domain.WebOffer
}

func (f recordedFetcher) Fetch(context.Context) ([]domain.WebOffer, error) {
	return f.offers, nil
}

func recordedFlats(t *testing.T) []domain.WebOffer {
	t.Helper()
	data, err := os.ReadFile("../adapters/stadtundland/testdata/page-0.json")
	if err != nil {
		t.Fatal(err)
	}

	var page struct {
		Data []json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(data, &page); err != nil {
		t.Fatal(err)
	}

	var offers []domain.WebOffer
	for _, raw := range page.Data {
		var item struct {
			Details struct {
				ImmoNumber string `json:"immoNumber"`
				ImmoType   string `json:"immoType"`
			} `json:"details"`
		}
		if err := json.Unmarshal(raw, &item); err != nil {
			t.Fatal(err)
		}

		if item.Details.ImmoType == "wohnung" {
			offers = append(offers, domain.WebOffer{Key: item.Details.ImmoNumber, Payload: raw})
		}
	}

	return offers
}

func runOneCheck(t *testing.T, pool *pgxpool.Pool, offers []domain.WebOffer) {
	t.Helper()
	parsers := map[string]service.ListingParser{stadtundland.Name: stadtundland.Parser{}}
	pipeline := sourcePipeline{
		listings: service.NewListingProcessor(repository.NewPostgresListingRepository(pool), parsers, rand.Reader),
		matching: service.NewMatchingProcessor(repository.NewPostgresMatchingRepository(pool), rand.Reader),
	}
	poller := websource.NewPoller(stadtundland.Name, recordedFetcher{offers: offers}, repository.NewPostgresWebSourceRepository(pool), pipeline)

	// The first check runs at once; the context ends during the wait after it.
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	if err := poller.Run(ctx); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal(err)
	}
}

func TestStadtUndLandOffersAreSentOnceAcrossRestarts(t *testing.T) {
	pool, err := pgxpool.New(t.Context(), testDatabaseURL(t))
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()

	user, err := repository.NewPostgresUserRepository(pool).RegisterTelegram(t.Context(), domain.User{ID: uuid.New(), TelegramID: "42"})
	if err != nil {
		t.Fatal(err)
	}

	filter := domain.ApartmentFilter{Location: []string{"Hellersdorf"}, NotificationLanguage: "de"}
	if err := repository.NewPostgresFilterRepository(pool).SaveActive(t.Context(), user.ID, filter); err != nil {
		t.Fatal(err)
	}

	offers := recordedFlats(t)
	runOneCheck(t, pool, offers)
	runOneCheck(t, pool, offers)

	var messages, notifications int
	var text string
	if err := pool.QueryRow(t.Context(), "SELECT count(*) FROM source_messages WHERE account_id = 0 AND source = 'stadtundland'").Scan(&messages); err != nil || messages != len(offers) {
		t.Fatal("offers saved again after restart", messages, err)
	}

	// Suhler Straße 42 (12629) and Jenaer Straße 54 (12627) are in Hellersdorf.
	if err := pool.QueryRow(t.Context(), "SELECT count(*), max(text) FROM listing_notifications WHERE user_id = $1", user.ID).Scan(&notifications, &text); err != nil || notifications != 2 {
		t.Fatal("wrong notifications", notifications, err)
	}

	if !strings.Contains(text, "Suhler Straße 42, 12629 Berlin") || !strings.HasSuffix(text, "\n\n🏢 Quelle: Stadt und Land") {
		t.Fatalf("wrong notification text: %q", text)
	}
}
