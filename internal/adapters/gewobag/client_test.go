package gewobag

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"apartbot/internal/domain"
)

type answer struct {
	status int
	body   string
}

type testClient struct {
	*Client
	requests *[]string
	waits    *[]time.Duration
	clock    *time.Time
}

// testServer serves the given pages by path and 404 for all others, like the site.
func testServer(t *testing.T, pages map[string]answer) testClient {
	t.Helper()
	var requests []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.RawQuery != "sort-by=recent" || r.Header.Get("User-Agent") != userAgent {
			w.WriteHeader(http.StatusBadRequest)
			return
		}

		requests = append(requests, r.URL.Path)
		page, ok := pages[r.URL.Path]
		if !ok {
			page = answer{status: http.StatusNotFound}
		}

		if page.status != 0 {
			w.WriteHeader(page.status)
		}

		_, _ = w.Write([]byte(page.body))
	}))
	t.Cleanup(server.Close)

	clock := time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)
	var waits []time.Duration
	client := &Client{url: server.URL + "/wohnung/", http: server.Client(), now: func() time.Time { return clock },
		wait: func(ctx context.Context, delay time.Duration) error {
			waits = append(waits, delay)
			return ctx.Err()
		}}
	return testClient{Client: client, requests: &requests, waits: &waits, clock: &clock}
}

func fixture(t *testing.T, name string) string {
	t.Helper()
	data, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}

	return string(data)
}

// results builds a page of a search with the given last page and one flat per number.
func results(last int, numbers ...string) answer {
	var body strings.Builder
	for _, number := range numbers {
		fmt.Fprintf(&body, `<article class="gw-offer"><a class="read-more-link" href="https://www.gewobag.de/x/mietangebote/%s/">Mietangebot</a></article>`, number)
	}

	if last > 1 {
		fmt.Fprintf(&body, `<ul class="page-numbers"><li><a class="page-numbers">%d</a></li><li><a class="next page-numbers">Next »</a></li></ul>`, last)
	}

	return answer{body: body.String()}
}

func threePages() map[string]answer {
	return map[string]answer{
		"/wohnung/":        results(3, "6", "5"),
		"/wohnung/page/2/": results(3, "4", "3"),
		"/wohnung/page/3/": results(3, "2", "1"),
	}
}

func keysOf(offers []domain.WebOffer) []string {
	keys := make([]string, 0, len(offers))
	for _, offer := range offers {
		keys = append(keys, offer.Key)
	}

	return keys
}

func wantReason(t *testing.T, err error, reason string) {
	t.Helper()
	var sourceErr *domain.SourceError
	if !errors.As(err, &sourceErr) || sourceErr.Reason != reason {
		t.Fatalf("got %v, want reason %s", err, reason)
	}
}

func TestFetchReadsRecordedPages(t *testing.T) {
	client := testServer(t, map[string]answer{
		"/wohnung/":        {body: fixture(t, "page-1.html")},
		"/wohnung/page/2/": results(5, "a"),
		"/wohnung/page/3/": results(5, "b"),
		"/wohnung/page/4/": results(5, "c"),
		"/wohnung/page/5/": {body: fixture(t, "page-5.html")},
	})
	offers, err := client.Fetch(t.Context())
	if err != nil {
		t.Fatal(err)
	}

	want := []string{"0100-01032-1201-0289", "6011-31045-0103-0044", "a", "b", "c", "7100-73800-0201-0044", "0100-01122-0101-0001"}
	if !slices.Equal(keysOf(offers), want) {
		t.Fatal("wrong flats", keysOf(offers))
	}

	if len(*client.requests) != 5 || !slices.Equal(*client.waits, slices.Repeat([]time.Duration{pagePause}, 4)) {
		t.Fatal("wrong paging", *client.requests, *client.waits)
	}

	var payload offerPayload
	if err := json.Unmarshal(offers[0].Payload, &payload); err != nil {
		t.Fatal(err)
	}

	if payload != (offerPayload{ID: "0100-01032-1201-0289", Link: "https://www.gewobag.de/fuer-mietinteressentinnen/mietangebote/0100-01032-1201-0289/",
		Locality: "Haselhorst", Address: "Langer-See-Str. 8, 13599 Berlin/Spandau", Size: "3 Zimmer | 84,89 m²", Rent: "ab 1.695,69€"}) {
		t.Fatalf("wrong payload %+v", payload)
	}
}

func TestFetchShortAndFullChecks(t *testing.T) {
	client := testServer(t, threePages())
	for i, step := range []struct {
		after    time.Duration
		requests int
		offers   int
	}{
		{0, 3, 6},
		{5 * time.Minute, 1, 2},
		{54 * time.Minute, 1, 2},
		{time.Minute, 3, 6},
		{time.Minute, 1, 2},
	} {
		*client.clock = client.clock.Add(step.after)
		*client.requests = nil
		offers, err := client.Fetch(t.Context())
		if err != nil || len(*client.requests) != step.requests || len(offers) != step.offers {
			t.Fatal("wrong check", i, *client.requests, len(offers), err)
		}
	}
}

func TestFetchFailedFullCheckStaysFull(t *testing.T) {
	pages := threePages()
	pages["/wohnung/page/3/"] = answer{status: http.StatusServiceUnavailable}
	client := testServer(t, pages)
	_, err := client.Fetch(t.Context())
	wantReason(t, err, "http_503")

	pages["/wohnung/page/3/"] = threePages()["/wohnung/page/3/"]
	offers, err := client.Fetch(t.Context())
	if err != nil || len(offers) != 6 {
		t.Fatal("next check is not full", len(offers), err)
	}
}

func TestFetchKeepsFlatMovedAcrossPagesOnce(t *testing.T) {
	client := testServer(t, map[string]answer{
		"/wohnung/":        results(2, "3", "2"),
		"/wohnung/page/2/": results(2, "2", "1"),
	})
	offers, err := client.Fetch(t.Context())
	if err != nil || !slices.Equal(keysOf(offers), []string{"3", "2", "1"}) {
		t.Fatal("duplicate flat", keysOf(offers), err)
	}
}

func TestFetchSinglePageSkipsFlatWithoutNumber(t *testing.T) {
	page := results(1, "7")
	page.body += `<article class="gw-offer"></article>` +
		`<article class="gw-offer"><a class="read-more-link" href="https://www.gewobag.de/x/mietangebote/"></a></article>` +
		`<article class="gw-offer"><a class="read-more-link" href="://bad"></a></article>`
	client := testServer(t, map[string]answer{"/wohnung/": page})
	offers, err := client.Fetch(t.Context())
	if err != nil || !slices.Equal(keysOf(offers), []string{"7"}) || len(*client.requests) != 1 {
		t.Fatal("wrong flats", keysOf(offers), err)
	}
}

func TestFetchFailures(t *testing.T) {
	for _, tc := range []struct {
		name   string
		pages  map[string]answer
		reason string
	}{
		{"http status", map[string]answer{"/wohnung/": {status: http.StatusForbidden}}, "http_403"},
		{"no flats", map[string]answer{"/wohnung/": {body: `<article><h2>Menü</h2></article>`}}, "layout"},
		{"no readable flat", map[string]answer{"/wohnung/": {body: `<article class="gw-offer"></article>`}}, "layout"},
		{"later page missing", map[string]answer{"/wohnung/": results(2, "1")}, "http_404"},
		{"too many pages", map[string]answer{"/wohnung/": results(51, "1")}, "too_many_pages"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := testServer(t, tc.pages).Fetch(t.Context())
			wantReason(t, err, tc.reason)
		})
	}
}

func TestFetchNetworkFailures(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		time.Sleep(200 * time.Millisecond)
	}))
	defer server.Close()

	client := &Client{url: server.URL, http: &http.Client{Timeout: 20 * time.Millisecond}, now: time.Now, wait: wait}
	_, err := client.Fetch(t.Context())
	wantReason(t, err, "timeout")

	client = &Client{url: "http://127.0.0.1:1/", http: &http.Client{}, now: time.Now, wait: wait}
	_, err = client.Fetch(t.Context())
	wantReason(t, err, "network")
}

func TestFetchStopsOnCancelDuringPause(t *testing.T) {
	client := testServer(t, threePages())
	ctx, cancel := context.WithCancel(t.Context())
	client.wait = func(ctx context.Context, delay time.Duration) error {
		cancel()
		return wait(ctx, delay)
	}

	if _, err := client.Fetch(ctx); !errors.Is(err, context.Canceled) || len(*client.requests) != 1 || !client.lastFull.IsZero() {
		t.Fatal("cancel not handled", err, *client.requests)
	}
}

func TestWait(t *testing.T) {
	if err := wait(t.Context(), time.Millisecond); err != nil {
		t.Fatal(err)
	}
}
