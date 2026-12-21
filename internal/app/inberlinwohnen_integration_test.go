package app

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"apartbot/internal/adapters/inberlinwohnen"
	"apartbot/internal/domain"
	"apartbot/internal/repository"
	"apartbot/internal/service"
	"apartbot/internal/websource"
)

func inBerlinWohnenOffer(t *testing.T, id, address, link string) domain.WebOffer {
	t.Helper()
	payload, err := json.Marshal(map[string]any{
		"itemId":  id,
		"details": map[string]string{"Adresse": address, "Zimmeranzahl": "3,0", "Wohnfläche": "56,29 m²", "Gesamtmiete": "607,17 €"},
		"link":    link,
	})
	if err != nil {
		t.Fatal(err)
	}

	return domain.WebOffer{Key: id, Payload: payload}
}

func runOneInBerlinWohnenCheck(t *testing.T, pool *pgxpool.Pool, offers []domain.WebOffer) {
	t.Helper()
	parsers := map[string]service.ListingParser{inberlinwohnen.Name: inberlinwohnen.Parser{}}
	pipeline := sourcePipeline{
		listings: service.NewListingProcessor(repository.NewPostgresListingRepository(pool), parsers, rand.Reader),
		matching: service.NewMatchingProcessor(repository.NewPostgresMatchingRepository(pool), rand.Reader),
	}
	poller := websource.NewPoller(inberlinwohnen.Name, recordedFetcher{offers: offers}, repository.NewPostgresWebSourceRepository(pool), pipeline)

	// The first check runs at once; the context ends during the wait after it.
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	if err := poller.Run(ctx); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal(err)
	}
}

func TestStadtUndLandFlatFromBothSourcesIsSentOnce(t *testing.T) {
	pool, err := pgxpool.New(t.Context(), testDatabaseURL(t))
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()

	user, err := repository.NewPostgresUserRepository(pool).RegisterTelegram(t.Context(), domain.User{ID: uuid.New(), TelegramID: "44"})
	if err != nil {
		t.Fatal(err)
	}

	filter := domain.ApartmentFilter{Location: []string{"Hellersdorf"}, NotificationLanguage: "de"}
	if err := repository.NewPostgresFilterRepository(pool).SaveActive(t.Context(), user.ID, filter); err != nil {
		t.Fatal(err)
	}

	// Stadt und Land sends Suhler Straße 42 and Jenaer Straße 54 (Hellersdorf).
	runOneCheck(t, pool, recordedFlats(t))

	// inberlinwohnen.de lists Suhler Straße 42 again, with its own link form,
	// and one degewo flat in Hellersdorf.
	offers := []domain.WebOffer{
		inBerlinWohnenOffer(t, "25001", "Suhler Straße 42, 12629, Marzahn-Hellersdorf", "https://stadtundland.de/wohnungssuche/1050%2F8119%2F00207"),
		inBerlinWohnenOffer(t, "25002", "Teststraße 1, 12629, Marzahn-Hellersdorf", "https://www.degewo.de/de/properties/W1100-00000-0000-0001.html"),
	}
	runOneInBerlinWohnenCheck(t, pool, offers)
	runOneInBerlinWohnenCheck(t, pool, offers)

	var messages int
	if err := pool.QueryRow(t.Context(), "SELECT count(*) FROM source_messages WHERE account_id = 0 AND source = 'inberlinwohnen'").Scan(&messages); err != nil || messages != len(offers) {
		t.Fatal("offers saved again after restart", messages, err)
	}

	rows, err := pool.Query(t.Context(), "SELECT text FROM listing_notifications WHERE user_id = $1 ORDER BY text", user.ID)
	if err != nil {
		t.Fatal(err)
	}

	texts, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		t.Fatal(err)
	}

	if len(texts) != 3 {
		t.Fatalf("got %d notifications, want 3: %q", len(texts), texts)
	}

	suhler := 0
	degewo := 0
	for _, text := range texts {
		if strings.Contains(text, "Suhler Straße 42") {
			suhler++
			if !strings.HasSuffix(text, "\n\n🏢 Quelle: Stadt und Land") {
				t.Fatalf("Suhler Straße 42 not from Stadt und Land: %q", text)
			}
		}

		if strings.Contains(text, "Teststraße 1, 12629 Berlin") && strings.HasSuffix(text, "\n\n🏢 Quelle: degewo (inberlinwohnen.de)") {
			degewo++
		}
	}

	if suhler != 1 || degewo != 1 {
		t.Fatalf("wrong notifications: %q", texts)
	}
}
