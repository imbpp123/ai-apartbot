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

	"apartbot/internal/adapters/gesobau"
	"apartbot/internal/domain"
	"apartbot/internal/repository"
	"apartbot/internal/service"
	"apartbot/internal/websource"
)

func gesobauFlats(t *testing.T) []domain.WebOffer {
	t.Helper()
	data, err := os.ReadFile("../adapters/gesobau/testdata/search.json")
	if err != nil {
		t.Fatal(err)
	}

	var items []struct {
		UID json.Number     `json:"uid"`
		Raw json.RawMessage `json:"raw"`
	}
	if err := json.Unmarshal(data, &items); err != nil {
		t.Fatal(err)
	}

	var offers []domain.WebOffer
	for _, item := range items {
		offers = append(offers, domain.WebOffer{Key: item.UID.String(), Payload: item.Raw})
	}

	return offers
}

func runOneGesobauCheck(t *testing.T, pool *pgxpool.Pool, offers []domain.WebOffer) {
	t.Helper()
	parsers := map[string]service.ListingParser{gesobau.Name: gesobau.Parser{}}
	pipeline := sourcePipeline{
		listings: service.NewListingProcessor(repository.NewPostgresListingRepository(pool), parsers, rand.Reader),
		matching: service.NewMatchingProcessor(repository.NewPostgresMatchingRepository(pool), rand.Reader),
	}
	poller := websource.NewPoller(gesobau.Name, recordedFetcher{offers: offers}, repository.NewPostgresWebSourceRepository(pool), pipeline)

	// The first check runs at once; the context ends during the wait after it.
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	if err := poller.Run(ctx); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal(err)
	}
}

func TestGesobauFlatIsSentOnceWithInBerlinWohnen(t *testing.T) {
	pool, err := pgxpool.New(t.Context(), testDatabaseURL(t))
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()

	user, err := repository.NewPostgresUserRepository(pool).RegisterTelegram(t.Context(), domain.User{ID: uuid.New(), TelegramID: "45"})
	if err != nil {
		t.Fatal(err)
	}

	filter := domain.ApartmentFilter{Location: []string{"Hellersdorf"}, NotificationLanguage: "de"}
	if err := repository.NewPostgresFilterRepository(pool).SaveActive(t.Context(), user.ID, filter); err != nil {
		t.Fatal(err)
	}

	runOneGesobauCheck(t, pool, gesobauFlats(t))

	// inberlinwohnen.de lists the same flat with another UUID.
	runOneInBerlinWohnenCheck(t, pool, []domain.WebOffer{inBerlinWohnenOffer(t, "25001", "Teststraße 9A, 12629, Marzahn-Hellersdorf",
		"https://www.gesobau.de/?immo_ref=10-00001-00002-1003-99999999-2222-4333-8444-555555555555")})

	var notifications int
	var text string
	if err := pool.QueryRow(t.Context(), "SELECT count(*), max(text) FROM listing_notifications WHERE user_id = $1", user.ID).Scan(&notifications, &text); err != nil || notifications != 1 {
		t.Fatal("wrong notifications", notifications, err)
	}

	if !strings.Contains(text, "Teststraße 9 A, 12629 Berlin") || !strings.HasSuffix(text, "\n\n🏢 Quelle: GESOBAU") {
		t.Fatalf("wrong notification text: %q", text)
	}
}
