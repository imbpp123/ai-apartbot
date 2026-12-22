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

	"apartbot/internal/adapters/howoge"
	"apartbot/internal/domain"
	"apartbot/internal/repository"
	"apartbot/internal/service"
	"apartbot/internal/websource"
)

func TestHowogeFlatFromBothSourcesIsSentOnce(t *testing.T) {
	pool, err := pgxpool.New(t.Context(), testDatabaseURL(t))
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()

	user, err := repository.NewPostgresUserRepository(pool).RegisterTelegram(t.Context(), domain.User{ID: uuid.New(), TelegramID: "45"})
	if err != nil {
		t.Fatal(err)
	}

	filter := domain.ApartmentFilter{Location: []string{"Buch"}, NotificationLanguage: "de"}
	if err := repository.NewPostgresFilterRepository(pool).SaveActive(t.Context(), user.ID, filter); err != nil {
		t.Fatal(err)
	}

	payload := `{"title":"Teststraße 13, 13125 Berlin","district":"Buch","rent":1053,"area":55,"rooms":2,` +
		`"link":"/immobiliensuche/wohnungssuche/detail/1770-10001-1.html"}`
	pipeline := sourcePipeline{
		listings: service.NewListingProcessor(repository.NewPostgresListingRepository(pool), map[string]service.ListingParser{howoge.Name: howoge.Parser{}}, rand.Reader),
		matching: service.NewMatchingProcessor(repository.NewPostgresMatchingRepository(pool), rand.Reader),
	}
	fetcher := recordedFetcher{offers: []domain.WebOffer{{Key: "1770-10001-1", Payload: []byte(payload)}}}
	poller := websource.NewPoller(howoge.Name, fetcher, repository.NewPostgresWebSourceRepository(pool), pipeline)

	// The first check runs at once; the context ends during the wait after it.
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	if err := poller.Run(ctx); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal(err)
	}

	runOneInBerlinWohnenCheck(t, pool, []domain.WebOffer{
		inBerlinWohnenOffer(t, "25003", "Teststraße 13, 13125, Pankow", "https://www.howoge.de/wohnungen-gewerbe/wohnungssuche/detail/1770-10001-1.html?t=ibw"),
	})

	var notifications int
	var text string
	if err := pool.QueryRow(t.Context(), "SELECT count(*), max(text) FROM listing_notifications WHERE user_id = $1", user.ID).Scan(&notifications, &text); err != nil || notifications != 1 {
		t.Fatal("wrong notifications", notifications, err)
	}

	if !strings.HasSuffix(text, "\n\n🏢 Quelle: HOWOGE") {
		t.Fatalf("wrong notification text: %q", text)
	}
}
