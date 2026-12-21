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

	"apartbot/internal/adapters/vonovia"
	"apartbot/internal/adapters/vonoviaapi"
	"apartbot/internal/domain"
	"apartbot/internal/repository"
	"apartbot/internal/service"
	"apartbot/internal/websource"
)

func recordedVonoviaFlats(t *testing.T) []domain.WebOffer {
	t.Helper()
	data, err := os.ReadFile("../adapters/vonoviaapi/testdata/vonovia-list.json")
	if err != nil {
		t.Fatal(err)
	}

	var page struct {
		Results []json.RawMessage `json:"results"`
	}
	if err := json.Unmarshal(data, &page); err != nil {
		t.Fatal(err)
	}

	var offers []domain.WebOffer
	for _, raw := range page.Results {
		var item struct {
			ID string `json:"wrk_id"`
		}
		if err := json.Unmarshal(raw, &item); err != nil {
			t.Fatal(err)
		}

		payload, err := json.Marshal(vonoviaapi.Payload{Item: raw, Warmmiete: "1.773,13"})
		if err != nil {
			t.Fatal(err)
		}

		offers = append(offers, domain.WebOffer{Key: item.ID, Payload: payload})
	}

	return offers
}

func runOneVonoviaCheck(t *testing.T, pool *pgxpool.Pool, offers []domain.WebOffer) {
	t.Helper()
	parsers := map[string]service.ListingParser{vonovia.Name: vonovia.NewParser()}
	pipeline := sourcePipeline{
		listings: service.NewListingProcessor(repository.NewPostgresListingRepository(pool), parsers, rand.Reader),
		matching: service.NewMatchingProcessor(repository.NewPostgresMatchingRepository(pool), rand.Reader),
	}
	poller := websource.NewPoller(vonovia.Name, recordedFetcher{offers: offers}, repository.NewPostgresWebSourceRepository(pool), pipeline)

	// The first check runs at once; the context ends during the wait after it.
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	if err := poller.Run(ctx); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal(err)
	}
}

func TestVonoviaOffersAreSentOnceAcrossRestarts(t *testing.T) {
	pool, err := pgxpool.New(t.Context(), testDatabaseURL(t))
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()

	user, err := repository.NewPostgresUserRepository(pool).RegisterTelegram(t.Context(), domain.User{ID: uuid.New(), TelegramID: "44"})
	if err != nil {
		t.Fatal(err)
	}

	filter := domain.ApartmentFilter{Location: []string{"Wilmersdorf"}, NotificationLanguage: "de"}
	if err := repository.NewPostgresFilterRepository(pool).SaveActive(t.Context(), user.ID, filter); err != nil {
		t.Fatal(err)
	}

	offers := recordedVonoviaFlats(t)
	runOneVonoviaCheck(t, pool, offers)

	// After a restart the exposé page of one flat fails: it comes as a
	// seen-only offer and must not be saved or sent again.
	seenOnly := append([]domain.WebOffer{{Key: offers[0].Key}}, offers[1:]...)
	runOneVonoviaCheck(t, pool, seenOnly)

	var messages, notifications int
	var text string
	if err := pool.QueryRow(t.Context(), "SELECT count(*) FROM source_messages WHERE account_id = 0 AND source = 'vonovia'").Scan(&messages); err != nil || messages != len(offers) {
		t.Fatal("offers saved again after restart", messages, err)
	}

	// Only Westfälische Str. 21 (Berlin OT Wilmersdorf) matches.
	if err := pool.QueryRow(t.Context(), "SELECT count(*), max(text) FROM listing_notifications WHERE user_id = $1", user.ID).Scan(&notifications, &text); err != nil || notifications != 1 {
		t.Fatal("wrong notifications", notifications, err)
	}

	if !strings.Contains(text, "Westfälische") || !strings.HasSuffix(text, "\n🏢 Quelle: Vonovia") {
		t.Fatalf("wrong notification text: %q", text)
	}
}
