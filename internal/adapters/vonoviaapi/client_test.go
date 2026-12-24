package vonoviaapi

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"apartbot/internal/domain"
)

type answer struct {
	status int
	body   string
}

// fakeSite serves the token, list pages by offset and exposé pages by slug.
type fakeSite struct {
	mu       sync.Mutex
	token    answer
	pages    map[int]answer
	exposes  map[string]answer
	queries  []string
	tokens   []string
	exposeOf []string
	onExpose func()
}

func (f *fakeSite) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	// The real sites answer 403 to the default Go User-Agent.
	if r.Header.Get("User-Agent") != userAgent {
		w.WriteHeader(http.StatusForbidden)
		return
	}

	f.mu.Lock()
	var reply answer
	onExpose := f.onExpose
	switch {
	case r.URL.Path == tokenPath:
		reply = f.token
	case strings.HasSuffix(r.URL.Path, "/list"):
		f.queries = append(f.queries, r.URL.Path+"?"+r.URL.RawQuery)
		f.tokens = append(f.tokens, r.Header.Get(tokenHeader))
		offset, _ := strconv.Atoi(r.URL.Query().Get("offset"))
		var ok bool
		reply, ok = f.pages[offset]
		if !ok {
			reply = answer{body: `{"paging":{"info":{"count":0,"limit":50}},"results":[]}`}
		}
	default:
		slug := r.URL.Path[strings.LastIndex(r.URL.Path, "/")+1:]
		f.exposeOf = append(f.exposeOf, r.URL.Path)
		var ok bool
		reply, ok = f.exposes[slug]
		if !ok {
			reply = answer{status: http.StatusNotFound}
		}
	}
	f.mu.Unlock()

	if onExpose != nil && !strings.HasPrefix(r.URL.Path, "/api/") {
		onExpose()
	}

	if reply.status != 0 {
		w.WriteHeader(reply.status)
	}

	_, _ = w.Write([]byte(reply.body))
}

func (f *fakeSite) exposeCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()

	return len(f.exposeOf)
}

func newFake(site Site, pages map[int]answer, exposes map[string]answer) (*fakeSite, *Client, func()) {
	fake := &fakeSite{token: answer{body: `{"token":"secret-token","ttl":900}`}, pages: pages, exposes: exposes}
	server := httptest.NewServer(fake)
	client := NewClient(site, server.Client())
	client.host = server.URL
	client.pause = 0
	return fake, client, server.Close
}

func testClient(t *testing.T, site Site, pages map[int]answer, exposes map[string]answer) (*fakeSite, *Client) {
	t.Helper()
	fake, client, stop := newFake(site, pages, exposes)
	t.Cleanup(stop)
	return fake, client
}

func fixture(t *testing.T, name string) string {
	t.Helper()
	data, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}

	return string(data)
}

func itemsPage(count int, ids ...string) string {
	results := make([]map[string]any, 0, len(ids))
	for _, id := range ids {
		results = append(results, map[string]any{"wrk_id": id, "slug": "flat-" + id, "anzahl_zimmer": 2})
	}

	body, _ := json.Marshal(map[string]any{"paging": map[string]any{"info": map[string]int{"count": count, "limit": 50}}, "results": results})
	return string(body)
}

func exposePage(warmmiete string) answer {
	return answer{body: `<ul><li><div class="name">Warmmiete&nbsp;</div><div class="description">` + warmmiete + ` €</div></li></ul>`}
}

func exposesFor(warmmiete string, ids ...string) map[string]answer {
	exposes := map[string]answer{}
	for _, id := range ids {
		exposes["flat-"+id] = exposePage(warmmiete)
	}

	return exposes
}

func keysOf(offers []domain.WebOffer) []string {
	keys := make([]string, 0, len(offers))
	for _, offer := range offers {
		keys = append(keys, offer.Key)
	}

	return keys
}

func payloadOf(t *testing.T, offer domain.WebOffer) Payload {
	t.Helper()
	var payload Payload
	if err := json.Unmarshal(offer.Payload, &payload); err != nil {
		t.Fatal("invalid payload", err, string(offer.Payload))
	}

	return payload
}

type logRecorder struct {
	mu      sync.Mutex
	records []string
}

func (r *logRecorder) Enabled(context.Context, slog.Level) bool { return true }

func (r *logRecorder) Handle(_ context.Context, record slog.Record) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	var b strings.Builder
	b.WriteString(record.Level.String() + " " + record.Message)
	record.Attrs(func(attr slog.Attr) bool {
		b.WriteString(" " + attr.String())
		return true
	})
	r.records = append(r.records, b.String())
	return nil
}

func (r *logRecorder) WithAttrs([]slog.Attr) slog.Handler { return r }

func (r *logRecorder) WithGroup(string) slog.Handler { return r }

func (r *logRecorder) level(level string) []string {
	r.mu.Lock()
	defer r.mu.Unlock()

	var found []string
	for _, record := range r.records {
		if strings.HasPrefix(record, level+" ") {
			found = append(found, record)
		}
	}

	return found
}

func recordLogs(t *testing.T) *logRecorder {
	t.Helper()
	recorder := &logRecorder{}
	previous := slog.Default()
	slog.SetDefault(slog.New(recorder))
	t.Cleanup(func() { slog.SetDefault(previous) })
	return recorder
}

func TestFetchVonoviaFixture(t *testing.T) {
	expose := answer{body: fixture(t, "vonovia-expose.html")}
	fake, client := testClient(t, Vonovia, map[int]answer{0: {body: fixture(t, "vonovia-list.json")}}, map[string]answer{
		"2-zimmer-neubauwohnung-mit-balkon-und-einbaukueche-in-wilmersdorf-82-1717640003": expose,
		"wohntraum-sanierte-2-zimmer-wohnung-mit-balkon-82-0480040008":                    expose,
		"hier-macht-wohnen-spass-1-zimmer-single-appartment-82-1016360005":                expose,
	})

	offers, err := client.Fetch(t.Context())
	if err != nil {
		t.Fatal(err)
	}

	if !slices.Equal(keysOf(offers), []string{"1717640003", "0480040008", "1016360005"}) {
		t.Fatal("wrong keys", keysOf(offers))
	}

	payload := payloadOf(t, offers[0])
	var item struct {
		Ort string `json:"ort"`
	}

	if err := json.Unmarshal(payload.Item, &item); err != nil || item.Ort != "Berlin OT Wilmersdorf" || payload.Warmmiete != "1.773,13" {
		t.Fatal("wrong payload", string(offers[0].Payload))
	}

	if !slices.Equal(fake.queries, []string{"/api/real-estate/list?city=Berlin&immoType=wohnung&limit=50&offset=0&rentType=miete"}) {
		t.Fatal("wrong list request", fake.queries)
	}

	if !slices.Equal(fake.tokens, []string{"secret-token"}) {
		t.Fatal("token header not sent", fake.tokens)
	}

	if fake.exposeOf[0] != "/zuhause-finden/immobilien/2-zimmer-neubauwohnung-mit-balkon-und-einbaukueche-in-wilmersdorf-82-1717640003" {
		t.Fatal("wrong exposé path", fake.exposeOf)
	}
}

func TestFetchDeutscheWohnenFixturePages(t *testing.T) {
	expose := answer{body: fixture(t, "deutschewohnen-expose.html")}
	exposes := map[string]answer{}
	for _, name := range []string{"deutschewohnen-list-0.json", "deutschewohnen-list-3.json"} {
		var page struct {
			Results []itemHeader `json:"results"`
		}

		if err := json.Unmarshal([]byte(fixture(t, name)), &page); err != nil {
			t.Fatal(err)
		}

		for _, item := range page.Results {
			exposes[item.Slug] = expose
		}
	}

	fake, client := testClient(t, DeutscheWohnen, map[int]answer{
		0: {body: fixture(t, "deutschewohnen-list-0.json")},
		3: {body: fixture(t, "deutschewohnen-list-3.json")},
	}, exposes)

	offers, err := client.Fetch(t.Context())
	if err != nil {
		t.Fatal(err)
	}

	if !slices.Equal(keysOf(offers), []string{"1787280016", "1687920001", "1492600002", "1664940008", "1488830003"}) {
		t.Fatal("wrong keys", keysOf(offers))
	}

	if payloadOf(t, offers[4]).Warmmiete != "1.280,84" {
		t.Fatal("wrong warmmiete", string(offers[4].Payload))
	}

	want := []string{
		"/api/deuwo-real-estate/list?city=Berlin&dataSet=deuwo&immoType=wohnung&limit=50&offset=0&rentType=miete",
		"/api/deuwo-real-estate/list?city=Berlin&dataSet=deuwo&immoType=wohnung&limit=50&offset=3&rentType=miete",
	}
	if !slices.Equal(fake.queries, want) {
		t.Fatal("wrong list requests", fake.queries)
	}

	if !strings.HasPrefix(fake.exposeOf[0], "/mieten/mietangebote/") {
		t.Fatal("wrong exposé path", fake.exposeOf)
	}
}

func TestFetchEmptyList(t *testing.T) {
	fake, client := testClient(t, Vonovia, nil, nil)
	offers, err := client.Fetch(t.Context())
	if err != nil || len(offers) != 0 || len(fake.queries) != 1 {
		t.Fatal("empty list", offers, err)
	}
}

func TestFetchStopsAtEmptyPageWhenCountIsTooHigh(t *testing.T) {
	fake, client := testClient(t, Vonovia, map[int]answer{
		0: {body: itemsPage(22, "a", "b")},
	}, exposesFor("980,00", "a", "b"))

	offers, err := client.Fetch(t.Context())
	if err != nil || !slices.Equal(keysOf(offers), []string{"a", "b"}) || len(fake.queries) != 2 {
		t.Fatal("flats lost when count is too high", keysOf(offers), err, fake.queries)
	}
}

func TestFetchKeepsFlatMovedAcrossPagesOnce(t *testing.T) {
	_, client := testClient(t, Vonovia, map[int]answer{
		0: {body: itemsPage(4, "a", "b")},
		2: {body: itemsPage(4, "b", "c")},
	}, exposesFor("980,00", "a", "b", "c"))

	offers, err := client.Fetch(t.Context())
	if err != nil || !slices.Equal(keysOf(offers), []string{"a", "b", "c"}) {
		t.Fatal("duplicate flat", keysOf(offers), err)
	}
}

func TestFetchSkipsFlatWithoutID(t *testing.T) {
	logs := recordLogs(t)
	_, client := testClient(t, Vonovia, map[int]answer{0: {body: itemsPage(2, "", "a")}}, exposesFor("980,00", "a"))

	offers, err := client.Fetch(t.Context())
	if err != nil || !slices.Equal(keysOf(offers), []string{"a"}) || len(logs.level("ERROR")) != 1 {
		t.Fatal("flat without id", keysOf(offers), err, logs.records)
	}
}

func TestFetchFlatWithoutSlugGoesToParser(t *testing.T) {
	body := `{"paging":{"info":{"count":1,"limit":50}},"results":[{"wrk_id":"a"}]}`
	fake, client := testClient(t, Vonovia, map[int]answer{0: {body: body}}, nil)

	offers, err := client.Fetch(t.Context())
	if err != nil || len(offers) != 1 || len(offers[0].Payload) == 0 || fake.exposeCount() != 0 {
		t.Fatal("flat without slug", offers, err)
	}

	if payloadOf(t, offers[0]).Warmmiete != "" {
		t.Fatal("unexpected warmmiete", string(offers[0].Payload))
	}
}

func TestFetchListFailures(t *testing.T) {
	for _, tc := range []struct {
		name   string
		token  answer
		pages  map[int]answer
		reason string
	}{
		{"token status", answer{status: http.StatusForbidden}, nil, "http_403"},
		{"token invalid json", answer{body: "<html>"}, nil, "invalid_json"},
		{"token missing", answer{body: `{"ttl":900}`}, nil, "invalid_json"},
		{"list status", answer{}, map[int]answer{0: {status: http.StatusNotAcceptable}}, "http_406"},
		{"list invalid json", answer{}, map[int]answer{0: {body: "<html>"}}, "invalid_json"},
		{"list missing count", answer{}, map[int]answer{0: {body: `{"results":[]}`}}, "invalid_json"},
		{"invalid item", answer{}, map[int]answer{0: {body: `{"paging":{"info":{"count":1}},"results":[1]}`}}, "invalid_json"},
		{"empty first page", answer{}, map[int]answer{0: {body: `{"paging":{"info":{"count":3}},"results":[]}`}}, "short_page"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fake, client := testClient(t, Vonovia, tc.pages, exposesFor("980,00", "a"))
			if tc.token != (answer{}) {
				fake.token = tc.token
			}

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

	client := NewClient(Vonovia, &http.Client{Timeout: 20 * time.Millisecond})
	client.host = server.URL
	_, err := client.Fetch(t.Context())
	var sourceErr *domain.SourceError
	if !errors.As(err, &sourceErr) || sourceErr.Reason != "timeout" {
		t.Fatal("timeout not classified", err)
	}

	client.host = "http://127.0.0.1:1"
	if _, err := client.Fetch(t.Context()); !errors.As(err, &sourceErr) || sourceErr.Reason != "network" {
		t.Fatal("network error not classified", err)
	}
}

func TestRequestTimeoutWithSharedClient(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		<-r.Context().Done()
	}))
	defer server.Close()

	client := NewClient(Vonovia, &http.Client{})
	client.host = server.URL
	client.timeout = 20 * time.Millisecond
	_, err := client.Fetch(t.Context())
	var sourceErr *domain.SourceError
	if !errors.As(err, &sourceErr) || sourceErr.Reason != "timeout" {
		t.Fatal("client without timeout must still time out", err)
	}
}

func TestFetchExposeFailures(t *testing.T) {
	for _, tc := range []struct {
		name   string
		expose answer
		reason string
	}{
		{"status", answer{status: http.StatusBadGateway}, "http_502"},
		{"no warmmiete", answer{body: "<html><body>Wartung</body></html>"}, "no_warmmiete"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			logs := recordLogs(t)
			_, client := testClient(t, Vonovia, map[int]answer{0: {body: itemsPage(2, "a", "b")}},
				map[string]answer{"flat-a": tc.expose, "flat-b": exposePage("980,00")})

			offers, err := client.Fetch(t.Context())
			if err != nil || !slices.Equal(keysOf(offers), []string{"a", "b"}) {
				t.Fatal("exposé failure stopped the check", keysOf(offers), err)
			}

			if len(offers[0].Payload) != 0 || len(offers[1].Payload) == 0 {
				t.Fatal("failed exposé must give a seen-only offer", offers)
			}

			warnings := logs.level("WARN")
			if len(warnings) != 1 || !strings.Contains(warnings[0], "reason="+tc.reason) || !strings.Contains(warnings[0], "source=vonovia") {
				t.Fatal("wrong warning", logs.records)
			}
		})
	}
}

func TestFetchExposeTimeout(t *testing.T) {
	logs := recordLogs(t)
	fake := &fakeSite{token: answer{body: `{"token":"t"}`}, pages: map[int]answer{0: {body: itemsPage(1, "a")}},
		exposes: exposesFor("980,00", "a"), onExpose: func() { time.Sleep(200 * time.Millisecond) }}
	server := httptest.NewServer(fake)
	defer server.Close()

	client := NewClient(Vonovia, &http.Client{Timeout: 50 * time.Millisecond})
	client.host = server.URL
	offers, err := client.Fetch(t.Context())
	if err != nil || len(offers) != 1 || len(offers[0].Payload) != 0 {
		t.Fatal("exposé timeout", offers, err)
	}

	if warnings := logs.level("WARN"); len(warnings) != 1 || !strings.Contains(warnings[0], "reason=timeout") {
		t.Fatal("wrong warning", logs.records)
	}
}

func TestThirdExposeFailureLogsOneError(t *testing.T) {
	logs := recordLogs(t)
	fake, client := testClient(t, Vonovia, map[int]answer{0: {body: itemsPage(1, "a")}},
		map[string]answer{"flat-a": {status: http.StatusInternalServerError}})

	for check := 1; check <= 4; check++ {
		if _, err := client.Fetch(t.Context()); err != nil {
			t.Fatal(err)
		}

		if logged := logs.level("ERROR"); (check < 3 && len(logged) != 0) || (check >= 3 && len(logged) != 1) {
			t.Fatal("wrong error count after check", check, logs.records)
		}
	}

	record := logs.level("ERROR")[0]
	if !strings.Contains(record, "reason=http_500") || strings.Contains(record, "flat-a") || strings.Contains(record, "http://") {
		t.Fatal("error must hold the reason only", record)
	}

	fake.mu.Lock()
	fake.exposes["flat-a"] = exposePage("980,00")
	fake.mu.Unlock()
	offers, err := client.Fetch(t.Context())
	if err != nil || len(offers[0].Payload) == 0 {
		t.Fatal("exposé did not recover", offers, err)
	}

	if client.failures["a"] != 0 {
		t.Fatal("success must reset the counter", client.failures)
	}
}

func TestSecondFetchUsesCache(t *testing.T) {
	fake, client := testClient(t, Vonovia, map[int]answer{0: {body: itemsPage(2, "a", "b")}}, exposesFor("980,00", "a", "b"))

	first, err := client.Fetch(t.Context())
	if err != nil {
		t.Fatal(err)
	}

	second, err := client.Fetch(t.Context())
	if err != nil {
		t.Fatal(err)
	}

	if fake.exposeCount() != 2 {
		t.Fatal("second fetch read exposé pages", fake.exposeOf)
	}

	if string(first[1].Payload) != string(second[1].Payload) {
		t.Fatal("cached payload differs", string(first[1].Payload), string(second[1].Payload))
	}

	if len(fake.queries) != 2 {
		t.Fatal("each fetch must read the list", fake.queries)
	}
}

func TestFetchForgetsUnlistedFlats(t *testing.T) {
	fake, client := testClient(t, Vonovia, map[int]answer{0: {body: itemsPage(2, "a", "b")}},
		map[string]answer{"flat-a": exposePage("980,00"), "flat-b": {status: http.StatusNotFound}})

	if _, err := client.Fetch(t.Context()); err != nil {
		t.Fatal(err)
	}

	if client.warmmiete["a"] != "980,00" || client.failures["b"] != 1 {
		t.Fatal("state not kept", client.warmmiete, client.failures)
	}

	fake.mu.Lock()
	fake.pages[0] = answer{body: itemsPage(1, "c")}
	fake.exposes["flat-c"] = exposePage("700,00")
	fake.mu.Unlock()
	if _, err := client.Fetch(t.Context()); err != nil {
		t.Fatal(err)
	}

	if len(client.warmmiete) != 1 || client.warmmiete["c"] != "700,00" || len(client.failures) != 0 {
		t.Fatal("unlisted flats not dropped", client.warmmiete, client.failures)
	}
}

func TestFetchPausesBetweenExposeReads(t *testing.T) {
	_, client := testClient(t, Vonovia, map[int]answer{0: {body: itemsPage(3, "a", "b", "c")}}, exposesFor("980,00", "a", "b", "c"))
	client.pause = 30 * time.Millisecond

	started := time.Now()
	if _, err := client.Fetch(t.Context()); err != nil {
		t.Fatal(err)
	}

	if elapsed := time.Since(started); elapsed < 60*time.Millisecond {
		t.Fatal("no pause between exposé reads", elapsed)
	}
}

func TestFetchStopsOnCancelDuringPause(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	fake := &fakeSite{token: answer{body: `{"token":"t"}`}, pages: map[int]answer{0: {body: itemsPage(2, "a", "b")}},
		exposes: exposesFor("980,00", "a", "b"), onExpose: func() {
			go func() {
				time.Sleep(50 * time.Millisecond)
				cancel()
			}()
		}}
	server := httptest.NewServer(fake)
	defer server.Close()

	client := NewClient(Vonovia, server.Client())
	client.host = server.URL
	client.pause = time.Hour

	done := make(chan error, 1)
	go func() {
		_, err := client.Fetch(ctx)
		done <- err
	}()

	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatal("wrong error", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("fetch did not stop")
	}

	if fake.exposeCount() != 1 {
		t.Fatal("read more exposé pages after cancel", fake.exposeOf)
	}
}

func TestExposeURL(t *testing.T) {
	if got := ExposeURL(Vonovia, "flat-82-1"); got != "https://www.vonovia.de/zuhause-finden/immobilien/flat-82-1" {
		t.Fatal(got)
	}

	if got := ExposeURL(DeutscheWohnen, "flat-89-1"); got != "https://www.deutsche-wohnen.com/mieten/mietangebote/flat-89-1" {
		t.Fatal(got)
	}
}
