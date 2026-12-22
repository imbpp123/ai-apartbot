package app

import (
	"context"
	"crypto/rand"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"apartbot/internal/adapters/degewo"
	"apartbot/internal/adapters/inberlinwohnen"
	"apartbot/internal/domain"
	"apartbot/internal/repository"
	"apartbot/internal/service"
	"apartbot/internal/websource"
)

// The same flat comes from degewo and from inberlinwohnen.de with one link.
func TestDegewoFlatIsSentOnceAcrossSources(t *testing.T) {
	pool, err := pgxpool.New(t.Context(), testDatabaseURL(t))
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()

	user, err := repository.NewPostgresUserRepository(pool).RegisterTelegram(t.Context(), domain.User{ID: uuid.New(), TelegramID: "44"})
	if err != nil {
		t.Fatal(err)
	}

	filter := domain.ApartmentFilter{Location: []string{"Marzahn"}, NotificationLanguage: "de"}
	if err := repository.NewPostgresFilterRepository(pool).SaveActive(t.Context(), user.ID, filter); err != nil {
		t.Fatal(err)
	}

	const link = "https://www.degewo.de/de/properties/W1400-10000-0001-0101.html"
	parsers := map[string]service.ListingParser{degewo.Name: degewo.Parser{}, inberlinwohnen.Name: inberlinwohnen.Parser{}}
	pipeline := sourcePipeline{
		listings: service.NewListingProcessor(repository.NewPostgresListingRepository(pool), parsers, rand.Reader),
		matching: service.NewMatchingProcessor(repository.NewPostgresMatchingRepository(pool), rand.Reader),
	}
	for _, source := range []struct{ name, key, payload string }{
		{degewo.Name, "W1400.10000.0001-0101", `{"id":"W1400.10000.0001-0101","details":{"Warmmiete":"436,63 €","Zimmer":"1","m²":"34,08"},
			"address":"Musterpromenade 1, 12679 Berlin","link":"` + link + `"}`},
		{inberlinwohnen.Name, "1", `{"itemId":"1","details":{"Zimmeranzahl":"1,0","Gesamtmiete":"436,63 €","Wohnfläche":"34,08 m²",
			"Adresse":"Musterpromenade 1, 12679, Marzahn-Hellersdorf"},"link":"` + link + `"}`},
	} {
		fetcher := recordedFetcher{offers: []domain.WebOffer{{Key: source.key, Payload: []byte(source.payload)}}}
		poller := websource.NewPoller(source.name, fetcher, repository.NewPostgresWebSourceRepository(pool), pipeline)

		// The first check runs at once; the context ends during the wait after it.
		ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
		if err := poller.Run(ctx); !errors.Is(err, context.DeadlineExceeded) {
			t.Fatal(err)
		}
		cancel()
	}

	var listings, notifications int
	var text string
	if err := pool.QueryRow(t.Context(), "SELECT count(*) FROM listings WHERE url = $1", link).Scan(&listings); err != nil || listings != 2 {
		t.Fatal("wrong listings", listings, err)
	}

	if err := pool.QueryRow(t.Context(), "SELECT count(*), max(text) FROM listing_notifications WHERE user_id = $1", user.ID).Scan(&notifications, &text); err != nil || notifications != 1 {
		t.Fatal("wrong notifications", notifications, err)
	}

	if !strings.Contains(text, "Musterpromenade 1") || !strings.HasSuffix(text, "\n\n🏢 Quelle: degewo") {
		t.Fatalf("wrong notification text: %q", text)
	}
}
