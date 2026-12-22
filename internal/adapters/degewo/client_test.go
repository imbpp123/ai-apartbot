package degewo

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

const (
	marzahn      = "W1400.10000.0001-0101"
	altglienicke = "W1100.20000.0002-0202"
	falkensee    = "W1100.30000.0003-0303"
	spandau      = "W1100.40000.0004-0404"
)

type answer struct {
	status int
	body   string
}

type testClient struct {
	*Client
	pages    map[string]answer
	requests *[]string
	waits    *int
}

func fixture(t *testing.T, name string) string {
	t.Helper()
	data, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}

	return string(data)
}

func exposePage(id, address string) answer {
	return answer{body: fmt.Sprintf(`<div class="c-definition-list__item c-definition-list__item--address"><dt>%s</dt><dd>%s</dd></div>`+
		`<button data-openimmo-bookmark-item-uid="%s"></button>`, address, id, id)}
}

func numberLink(id string) string {
	return "/de/properties/" + strings.ReplaceAll(id, ".", "-") + ".html"
}

// site serves the recorded markup: two list pages and one page for each flat.
func site(t *testing.T) testClient {
	t.Helper()
	pages := map[string]answer{
		"/immosuche":             {body: fixture(t, "page-1.html")},
		"/immosuche?page=2":      {body: fixture(t, "page-2.html")},
		numberLink(marzahn):      {body: fixture(t, "expose.html")},
		numberLink(altglienicke): exposePage(altglienicke, "Musterstraße 2, 12524 Berlin"),
		numberLink(falkensee):    exposePage(falkensee, "Musterallee 3, 14612 Falkensee"),
		numberLink(spandau):      exposePage(spandau, "Musterweg 4A, 13599 Berlin"),
	}
	var requests []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		key := r.URL.Path
		if r.URL.Query().Get("tx_openimmo_immobilie[page]") == "2" && r.URL.Query().Get("cHash") != "" {
			key += "?page=2"
			if _, err := r.Cookie("session"); err != nil {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
		}

		requests = append(requests, key)
		page, ok := pages[key]
		if r.Header.Get("User-Agent") != userAgent || !ok {
			w.WriteHeader(http.StatusNotFound)
			return
		}

		http.SetCookie(w, &http.Cookie{Name: "session", Value: "1"})
		if page.status != 0 {
			w.WriteHeader(page.status)
		}

		_, _ = w.Write([]byte(page.body))
	}))
	t.Cleanup(server.Close)

	waits := 0
	client := NewClient()
	client.site = server.URL
	client.wait = func(ctx context.Context, _ time.Duration) error {
		waits++
		return ctx.Err()
	}
	return testClient{Client: client, pages: pages, requests: &requests, waits: &waits}
}

func reasonOf(t *testing.T, err error) string {
	t.Helper()
	var failure *domain.SourceError
	if !errors.As(err, &failure) {
		t.Fatalf("not a source error: %v", err)
	}

	return failure.Reason
}

func keysOf(offers []domain.WebOffer) []string {
	var keys []string
	for _, offer := range offers {
		keys = append(keys, offer.Key)
	}

	return keys
}

func payloadOf(t *testing.T, offers []domain.WebOffer, key string) offerPayload {
	t.Helper()
	for _, offer := range offers {
		if offer.Key != key {
			continue
		}

		var payload offerPayload
		if err := json.Unmarshal(offer.Payload, &payload); err != nil {
			t.Fatal(err)
		}

		return payload
	}

	t.Fatal("offer not found", key)
	return offerPayload{}
}

func TestFetchReadsAllPagesAndEachFlatOnce(t *testing.T) {
	client := site(t)
	offers, err := client.Fetch(t.Context())
	if err != nil {
		t.Fatal(err)
	}

	if !slices.Equal(keysOf(offers), []string{marzahn, altglienicke, spandau}) {
		t.Fatal("want the Berlin flats only", keysOf(offers))
	}

	got := payloadOf(t, offers, altglienicke)
	if got.Details["Warmmiete"] != "1.218,36 €" || got.Details["Zimmer"] != "2,5" || got.Details["m²"] != "70,76" ||
		got.Address != "Musterstraße 2, 12524 Berlin" || got.Link != "https://www.degewo.de/de/properties/W1100-20000-0002-0202.html" {
		t.Fatalf("wrong payload %+v", got)
	}

	if len(*client.requests) != 6 || *client.waits != 6 {
		t.Fatal("wrong requests", *client.requests, *client.waits)
	}

	*client.requests = nil
	again, err := client.Fetch(t.Context())
	if err != nil || len(again) != 3 {
		t.Fatal(again, err)
	}

	if !slices.Equal(*client.requests, []string{"/immosuche", "/immosuche?page=2"}) {
		t.Fatal("known flats must not be read again", *client.requests)
	}
}

func TestFetchUsesListLinkForRelistedFlat(t *testing.T) {
	inactive := exposePage(marzahn, "Musterpromenade 1, 12679 Berlin")
	inactive.body = "<h2> Inserat deaktiviert </h2>" + inactive.body
	for name, page := range map[string]answer{
		"old offer":  inactive,
		"other flat": exposePage(spandau, "Musterweg 4A, 13599 Berlin"),
		"not found":  {status: http.StatusNotFound},
	} {
		t.Run(name, func(t *testing.T) {
			client := site(t)
			client.pages[numberLink(marzahn)] = page
			client.pages["/immosuche/details/helle-wohnung-1"] = answer{body: fixture(t, "expose.html")}
			offers, err := client.Fetch(t.Context())
			if err != nil {
				t.Fatal(err)
			}

			got := payloadOf(t, offers, marzahn)
			if got.Link != "https://www.degewo.de/immosuche/details/helle-wohnung-1" || got.Address != "Musterpromenade 1, 12679 Berlin" {
				t.Fatalf("wrong payload %+v", got)
			}
		})
	}
}

func TestFetchKeepsKeyWhenExposeFails(t *testing.T) {
	client := site(t)
	client.pages[numberLink(marzahn)] = answer{status: http.StatusServiceUnavailable}
	// The list link works, but a flat with that link would come twice.
	client.pages["/immosuche/details/helle-wohnung-1"] = answer{body: fixture(t, "expose.html")}
	for range alertFailures {
		offers, err := client.Fetch(t.Context())
		if err != nil || len(offers) != 3 || offers[0].Key != marzahn || offers[0].Payload != nil {
			t.Fatal(offers, err)
		}
	}

	if client.failures[marzahn] != alertFailures {
		t.Fatal("failures not counted", client.failures)
	}

	client.pages[numberLink(marzahn)] = answer{body: fixture(t, "expose.html")}
	offers, err := client.Fetch(t.Context())
	if err != nil || offers[0].Payload == nil || len(client.failures) != 0 {
		t.Fatal("flat must be read at the next check", offers, err)
	}
}

func TestFetchStopsWhenSiteRefuses(t *testing.T) {
	for status, want := range map[int]string{http.StatusForbidden: "http_403", http.StatusTooManyRequests: "http_429"} {
		client := site(t)
		client.pages[numberLink(altglienicke)] = answer{status: status}
		offers, err := client.Fetch(t.Context())
		if offers != nil || reasonOf(t, err) != want {
			t.Fatal(offers, err)
		}

		if last := (*client.requests)[len(*client.requests)-1]; last != numberLink(altglienicke) {
			t.Fatal("request after the refusal", last)
		}

		if len(client.failures) != 0 {
			t.Fatal("a refusal is not a failure of the flat")
		}
	}
}

func TestFetchForgetsUnlistedFlats(t *testing.T) {
	client := site(t)
	if _, err := client.Fetch(t.Context()); err != nil {
		t.Fatal(err)
	}

	client.pages["/immosuche"] = answer{body: `<p class="results-count">0 Ergebnisse</p>`}
	offers, err := client.Fetch(t.Context())
	if err != nil || len(offers) != 0 || len(client.exposes) != 0 {
		t.Fatal(offers, err, client.exposes)
	}
}

func TestFetchListErrors(t *testing.T) {
	first := fixture(t, "page-1.html")
	for name, tc := range map[string]struct {
		page answer
		want string
	}{
		"refused":       {answer{status: http.StatusForbidden}, "http_403"},
		"no total":      {answer{body: "<html></html>"}, "layout"},
		"no flats":      {answer{body: `<p class="results-count">4 Ergebnisse</p>`}, "short_page"},
		"no flat IDs":   {answer{body: strings.ReplaceAll(first, idAttribute, "data-x")}, "layout"},
		"no navigation": {answer{body: strings.ReplaceAll(first, nextClass, "x")}, "layout"},
		"foreign link":  {answer{body: strings.ReplaceAll(first, `href="/immosuche?`, `href="https://example.com/?`)}, "layout"},
		"endless":       {answer{body: strings.ReplaceAll(first, "D=2", "D=1")}, "too_many_pages"},
	} {
		t.Run(name, func(t *testing.T) {
			client := site(t)
			client.pages["/immosuche"] = tc.page
			offers, err := client.Fetch(t.Context())
			if offers != nil || reasonOf(t, err) != tc.want {
				t.Fatal(offers, err)
			}
		})
	}
}

func TestFetchFailsWhenLaterPageFails(t *testing.T) {
	client := site(t)
	client.pages["/immosuche?page=2"] = answer{status: http.StatusBadGateway}
	if offers, err := client.Fetch(t.Context()); offers != nil || reasonOf(t, err) != "http_502" {
		t.Fatal(offers, err)
	}
}

func TestFetchStopsWithContext(t *testing.T) {
	client := site(t)
	ctx, cancel := context.WithCancel(t.Context())
	client.wait = func(context.Context, time.Duration) error {
		if len(*client.requests) == 3 {
			cancel()
		}

		return ctx.Err()
	}
	if _, err := client.Fetch(ctx); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}

	if len(client.failures) != 0 {
		t.Fatal("a stopped check is not a failure of the flat")
	}
}

func TestReadAddressErrors(t *testing.T) {
	if _, err := readAddress(exposePage(marzahn, "Berlin").body, marzahn); reasonOf(t, err) != "no_address" {
		t.Fatal(err)
	}
}
