package inberlinwohnen

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"apartbot/internal/domain"
)

type page struct {
	status int
	body   string
}

type testClient struct {
	*Client
	requests *[]int
	waits    *[]time.Duration
	clock    *time.Time
}

func testServer(t *testing.T, pages map[int]page) testClient {
	t.Helper()
	var requests []int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		number, err := strconv.Atoi(r.URL.Query().Get("page"))
		if r.Method != http.MethodGet || r.URL.Path != "/wohnungsfinder/" || r.Header.Get("User-Agent") != userAgent || err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}

		requests = append(requests, number)
		answer, ok := pages[number]
		if !ok {
			answer = page{body: finder(0)}
		}

		if answer.status != 0 {
			w.WriteHeader(answer.status)
		}

		_, _ = w.Write([]byte(answer.body))
	}))
	t.Cleanup(server.Close)

	clock := time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)
	var waits []time.Duration
	client := &Client{url: server.URL + "/wohnungsfinder/", http: server.Client(), now: func() time.Time { return clock },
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

// finder builds a finder page with the given total and one flat per ID.
func finder(total int, ids ...string) string {
	var body strings.Builder
	fmt.Fprintf(&body, "<html><body><span>Wir haben %s Wohnungen für Sie gefunden</span>", germanInt(total))
	for _, id := range ids {
		fmt.Fprintf(&body, `<div id="apartment-%s"><a wire:click="processDeeplink" href="https://www.degewo.de/%s.html">Alle Details</a>`+
			`<dl><dt>Zimmeranzahl:</dt><dd>2,0</dd></dl></div>`, id, id)
	}

	body.WriteString("</body></html>")
	return body.String()
}

func germanInt(value int) string {
	text := strconv.Itoa(value)
	for i := len(text) - 3; i > 0; i -= 3 {
		text = text[:i] + "." + text[i:]
	}

	return text
}

// fullFinder serves total flats with ten per page and IDs counting down.
func fullFinder(total int) map[int]page {
	pages := map[int]page{}
	for number := 1; (number-1)*perPage < total; number++ {
		var ids []string
		for i := (number - 1) * perPage; i < min(total, number*perPage); i++ {
			ids = append(ids, strconv.Itoa(total-i))
		}

		pages[number] = page{body: finder(total, ids...)}
	}

	return pages
}

func keysOf(offers []domain.WebOffer) []string {
	keys := make([]string, 0, len(offers))
	for _, offer := range offers {
		keys = append(keys, offer.Key)
	}

	return keys
}

func pageRange(first, last int) []int {
	var pages []int
	for number := first; number <= last; number++ {
		pages = append(pages, number)
	}

	return pages
}

func TestFetchReadsRecordedPages(t *testing.T) {
	pages := fullFinder(504)
	pages[1] = page{body: fixture(t, "page-1.html")}
	pages[2] = page{body: fixture(t, "page-2.html")}
	pages[51] = page{body: fixture(t, "page-51.html")}
	client := testServer(t, pages)

	offers, err := client.Fetch(t.Context())
	if err != nil {
		t.Fatal(err)
	}

	if !slices.Equal(*client.requests, pageRange(1, 51)) || len(*client.waits) != 50 || (*client.waits)[0] != pagePause {
		t.Fatal("wrong paging", *client.requests, len(*client.waits))
	}

	keys := keysOf(offers)
	if len(keys) != 2+2+48*10+2 || keys[0] != "25698" || keys[2] != "25672" || keys[3] != "25670" || keys[len(keys)-1] != "5932" {
		t.Fatal("wrong flats", len(keys), keys[:4], keys[len(keys)-1])
	}

	var payload offerPayload
	if err := json.Unmarshal(offers[0].Payload, &payload); err != nil {
		t.Fatal(err)
	}

	if payload.ItemID != "25698" || payload.Link != "https://www.degewo.de/de/properties/W1100-22215-0023-0402.html" ||
		payload.Details["Adresse"] != "Gartenfelder Straße 47A, 13599, Spandau" || payload.Details["Gesamtmiete"] != "393,54 €" ||
		payload.Details["Wohnfläche"] != "30,22 m²" || payload.Details["WBS"] != "nicht erforderlich" || payload.Details["Heizung"] != "Fernwärme" {
		t.Fatalf("wrong payload %+v", payload)
	}

	if err := json.Unmarshal(offers[2].Payload, &payload); err != nil || payload.Details["Heizung"] != "Fußbodenheizung Zentralheizung" {
		t.Fatal("line breaks not read as spaces", payload.Details["Heizung"], err)
	}
}

func TestFetchShortAndFullChecks(t *testing.T) {
	client := testServer(t, fullFinder(504))
	check := func(wantPages []int, wantOffers int) {
		t.Helper()
		*client.requests = nil
		offers, err := client.Fetch(t.Context())
		if err != nil || !slices.Equal(*client.requests, wantPages) || len(offers) != wantOffers {
			t.Fatal("wrong check", *client.requests, len(offers), err)
		}
	}

	check(pageRange(1, 51), 504)

	*client.clock = client.clock.Add(5 * time.Minute)
	check(pageRange(1, 3), 30)

	*client.clock = client.clock.Add(54 * time.Minute)
	check(pageRange(1, 3), 30)

	*client.clock = client.clock.Add(time.Minute)
	check(pageRange(1, 51), 504)

	*client.clock = client.clock.Add(time.Minute)
	check(pageRange(1, 3), 30)
}

func TestFetchFailedFullCheckStaysFull(t *testing.T) {
	pages := fullFinder(40)
	pages[3] = page{status: http.StatusServiceUnavailable}
	client := testServer(t, pages)
	if _, err := client.Fetch(t.Context()); err == nil {
		t.Fatal("failure not returned")
	}

	pages[3] = fullFinder(40)[3]
	*client.clock = client.clock.Add(5 * time.Minute)
	*client.requests = nil
	offers, err := client.Fetch(t.Context())
	if err != nil || !slices.Equal(*client.requests, pageRange(1, 4)) || len(offers) != 40 {
		t.Fatal("next check is not full", *client.requests, len(offers), err)
	}
}

func TestFetchFewPages(t *testing.T) {
	client := testServer(t, fullFinder(15))
	offers, err := client.Fetch(t.Context())
	if err != nil || len(offers) != 15 || !slices.Equal(*client.requests, []int{1, 2}) {
		t.Fatal("full check", *client.requests, err)
	}

	*client.clock = client.clock.Add(5 * time.Minute)
	*client.requests = nil
	offers, err = client.Fetch(t.Context())
	if err != nil || len(offers) != 15 || !slices.Equal(*client.requests, []int{1, 2}) {
		t.Fatal("short check", *client.requests, err)
	}
}

func TestFetchEmptyFinder(t *testing.T) {
	client := testServer(t, map[int]page{1: {body: finder(0)}})
	offers, err := client.Fetch(t.Context())
	if err != nil || len(offers) != 0 || len(*client.requests) != 1 || len(*client.waits) != 0 {
		t.Fatal("empty finder", offers, err)
	}

	if client.lastFull.IsZero() {
		t.Fatal("empty full check not counted")
	}
}

func TestFetchKeepsFlatMovedAcrossPagesOnce(t *testing.T) {
	client := testServer(t, map[int]page{
		1: {body: finder(14, "1", "2")},
		2: {body: finder(14, "2", "3")},
	})
	offers, err := client.Fetch(t.Context())
	if err != nil || !slices.Equal(keysOf(offers), []string{"1", "2", "3"}) {
		t.Fatal("duplicate flat", keysOf(offers), err)
	}
}

func TestFetchSkipsFlatWithoutID(t *testing.T) {
	body := strings.Replace(finder(2, "x", "7"), `id="apartment-x"`, `id="apartment-"`, 1)
	client := testServer(t, map[int]page{1: {body: body}})
	offers, err := client.Fetch(t.Context())
	if err != nil || !slices.Equal(keysOf(offers), []string{"7"}) {
		t.Fatal("flat without id", keysOf(offers), err)
	}
}

func TestFetchLargeTotal(t *testing.T) {
	client := testServer(t, map[int]page{1: {body: finder(1234, "1")}})
	_, err := client.Fetch(t.Context())
	var sourceErr *domain.SourceError
	if !errors.As(err, &sourceErr) || sourceErr.Reason != "short_page" || len(*client.requests) != 2 {
		t.Fatal("German thousands total not read", err, *client.requests)
	}
}

func TestFetchFailures(t *testing.T) {
	for _, tc := range []struct {
		name   string
		pages  map[int]page
		reason string
	}{
		{"http status", map[int]page{1: {status: http.StatusServiceUnavailable, body: "down"}}, "http_503"},
		{"redirect status", map[int]page{1: {status: http.StatusNotModified}}, "http_304"},
		{"missing total", map[int]page{1: {body: "<html><body><p>Wartung</p></body></html>"}}, "layout"},
		{"no readable flat", map[int]page{1: {body: `<span>Wir haben 2 Wohnungen</span><div id="apartment-a"></div><div id="apartment-b"></div>`}}, "layout"},
		{"empty first page", map[int]page{1: {body: finder(5)}}, "short_page"},
		{"empty later page", map[int]page{1: {body: finder(20, "1")}, 2: {body: finder(20)}}, "short_page"},
		{"later page without total", map[int]page{1: {body: finder(20, "1")}, 2: {body: "<html></html>"}}, "layout"},
		{"too many pages", map[int]page{1: {body: finder(2001, "1")}}, "too_many_pages"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client := testServer(t, tc.pages)
			_, err := client.Fetch(t.Context())
			var sourceErr *domain.SourceError
			if !errors.As(err, &sourceErr) || sourceErr.Reason != tc.reason {
				t.Fatal("wrong failure", err)
			}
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
	var sourceErr *domain.SourceError
	if !errors.As(err, &sourceErr) || sourceErr.Reason != "timeout" {
		t.Fatal("timeout not classified", err)
	}

	client = &Client{url: "http://127.0.0.1:1", http: &http.Client{}, now: time.Now, wait: wait}
	if _, err := client.Fetch(t.Context()); !errors.As(err, &sourceErr) || sourceErr.Reason != "network" {
		t.Fatal("network error not classified", err)
	}
}

func TestFetchStopsOnCancelDuringPause(t *testing.T) {
	client := testServer(t, fullFinder(30))
	ctx, cancel := context.WithCancel(t.Context())
	client.wait = func(ctx context.Context, delay time.Duration) error {
		cancel()
		return wait(ctx, delay)
	}

	if _, err := client.Fetch(ctx); !errors.Is(err, context.Canceled) || len(*client.requests) != 1 {
		t.Fatal("cancel not returned", err, *client.requests)
	}

	if !client.lastFull.IsZero() {
		t.Fatal("cancelled check counted as full")
	}
}

func TestFetchStopsOnCancelDuringRequest(t *testing.T) {
	started := make(chan struct{})
	stop := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		close(started)
		select {
		case <-r.Context().Done():
		case <-stop:
		}
	}))
	defer server.Close()
	defer close(stop)

	ctx, cancel := context.WithCancel(t.Context())
	go func() {
		<-started
		cancel()
	}()

	client := &Client{url: server.URL, http: server.Client(), now: time.Now, wait: wait}
	if _, err := client.Fetch(ctx); !errors.Is(err, context.Canceled) {
		t.Fatal("cancel not returned", err)
	}
}

func TestWait(t *testing.T) {
	if err := wait(t.Context(), time.Millisecond); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := wait(ctx, time.Hour); !errors.Is(err, context.Canceled) {
		t.Fatal("wait ignored cancel", err)
	}
}

func TestNewClient(t *testing.T) {
	client := NewClient()
	if client.url != finderURL || client.http.Timeout != requestTimeout || client.now == nil || client.wait == nil {
		t.Fatal("wrong client defaults")
	}
}
