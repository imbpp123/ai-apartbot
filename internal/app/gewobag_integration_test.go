package app

import (
	"context"
	"crypto/rand"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"apartbot/internal/adapters/gewobag"
	"apartbot/internal/domain"
	"apartbot/internal/repository"
	"apartbot/internal/service"
	"apartbot/internal/websource"
)

func TestGewobagFlatFromBothSourcesIsSentOnce(t *testing.T) {
	pool, err := pgxpool.New(t.Context(), testDatabaseURL(t))
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()

	user, err := repository.NewPostgresUserRepository(pool).RegisterTelegram(t.Context(), domain.User{ID: uuid.New(), TelegramID: "45"})
	if err != nil {
		t.Fatal(err)
	}

	filter := domain.ApartmentFilter{Location: []string{"Siemensstadt"}, NotificationLanguage: "de"}
	if err := repository.NewPostgresFilterRepository(pool).SaveActive(t.Context(), user.ID, filter); err != nil {
		t.Fatal(err)
	}

	const link = "https://www.gewobag.de/fuer-mietinteressentinnen/mietangebote/0100-1"
	offers := []domain.WebOffer{{Key: "0100-1", Payload: []byte(`{"id":"0100-1","link":"` + link + `/","locality":"Siemensstadt",` +
		`"address":"Alandstr. 53, 13599 Berlin/Spandau","size":"2 Zimmer | 53,77 m²","rent":"ab 822,68€"}`)}}
	pipeline := sourcePipeline{
		listings: service.NewListingProcessor(repository.NewPostgresListingRepository(pool), map[string]service.ListingParser{gewobag.Name: gewobag.Parser{}}, rand.Reader),
		matching: service.NewMatchingProcessor(repository.NewPostgresMatchingRepository(pool), rand.Reader),
	}
	poller := websource.NewPoller(gewobag.Name, recordedFetcher{offers: offers}, repository.NewPostgresWebSourceRepository(pool), pipeline)

	// The first check runs at once; the context ends during the wait after it.
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	if err := poller.Run(ctx); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal(err)
	}

	// inberlinwohnen.de lists the same flat with a link without the last slash.
	runOneInBerlinWohnenCheck(t, pool, []domain.WebOffer{inBerlinWohnenOffer(t, "25001", "Alandstr. 53, 13599, Spandau", link)})

	rows, err := pool.Query(t.Context(), "SELECT text FROM listing_notifications WHERE user_id = $1", user.ID)
	if err != nil {
		t.Fatal(err)
	}

	texts, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		t.Fatal(err)
	}

	if len(texts) != 1 || !strings.Contains(texts[0], "Alandstr. 53, 13599 Berlin\n") || !strings.HasSuffix(texts[0], "\n\n🏢 Quelle: Gewobag") {
		t.Fatalf("want one Gewobag notification: %q", texts)
	}
}
