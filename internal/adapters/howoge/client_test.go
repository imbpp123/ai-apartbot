package howoge

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"apartbot/internal/domain"
)

func testClient(t *testing.T, status int, bodies ...string) *Client {
	t.Helper()
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.Header.Get("User-Agent") != userAgent || r.URL.Query().Get("type") != "999" ||
			r.URL.Query().Get("tx_howrealestate_json_list[action]") != "immoList" || r.PostFormValue("tx_howrealestate_json_list[page]") != "1" {
			w.WriteHeader(http.StatusBadRequest)
			return
		}

		w.WriteHeader(status)
		_, _ = w.Write([]byte(bodies[min(calls, len(bodies)-1)]))
		calls++
	}))
	t.Cleanup(server.Close)
	return &Client{url: server.URL + strings.TrimPrefix(searchURL, "https://www.howoge.de"), http: server.Client()}
}

// fixture is an answer in the format of the site with made-up flats.
func fixture(t *testing.T) string {
	t.Helper()
	data, err := os.ReadFile("testdata/search.json")
	if err != nil {
		t.Fatal(err)
	}

	return string(data)
}

func searchAnswer(count, projects int, flats ...map[string]any) string {
	if flats == nil {
		flats = []map[string]any{}
	}

	body, _ := json.Marshal(map[string]any{"immocount": count, "teasercount": projects, "immoobjects": flats})
	return string(body)
}

func keysOf(offers []domain.WebOffer) []string {
	keys := make([]string, 0, len(offers))
	for _, offer := range offers {
		keys = append(keys, offer.Key)
	}

	return keys
}

func recordLogs(t *testing.T) *bytes.Buffer {
	t.Helper()
	logs := &bytes.Buffer{}
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(logs, nil)))
	t.Cleanup(func() { slog.SetDefault(previous) })
	return logs
}

func TestFetchKeepsOnlyBerlinFlats(t *testing.T) {
	logs := recordLogs(t)
	offers, err := testClient(t, http.StatusOK, fixture(t)).Fetch(t.Context())
	if err != nil {
		t.Fatal(err)
	}

	if !slices.Equal(keysOf(offers), []string{"1770-10001-1", "1771-10003-3", "1771-10004-4"}) {
		t.Fatal("wrong flats", keysOf(offers))
	}

	var payload map[string]any
	if err := json.Unmarshal(offers[1].Payload, &payload); err != nil || payload["wbs"] != "ja" || payload["notice"] != "WBS erforderlich" {
		t.Fatal("raw flat JSON was not kept", string(offers[1].Payload))
	}

	if logs.Len() > 0 {
		t.Fatal("complete list was reported", logs)
	}
}

func TestFetchEmptySearch(t *testing.T) {
	offers, err := testClient(t, http.StatusOK, searchAnswer(0, 0)).Fetch(t.Context())
	if err != nil || len(offers) != 0 {
		t.Fatal("empty search", offers, err)
	}
}

func TestFetchSkipsDuplicatesAndFlatsWithoutNumber(t *testing.T) {
	logs := recordLogs(t)
	noNumber := validFlat()
	noNumber["link"] = "/immobiliensuche/neubauprojekte/test.html"

	offers, err := testClient(t, http.StatusOK, searchAnswer(3, 0, validFlat(), noNumber, validFlat())).Fetch(t.Context())
	if err != nil || !slices.Equal(keysOf(offers), []string{"1770-10001-1"}) {
		t.Fatal("wrong flats", keysOf(offers), err)
	}

	if !strings.Contains(logs.String(), "reason=missing_id") {
		t.Fatal("skipped flat not reported", logs)
	}
}

func TestFetchKeepsOtherFlatsWhenOneHasBadValues(t *testing.T) {
	bad := validFlat()
	bad["rent"] = "auf Anfrage"
	bad["link"] = "/immobiliensuche/wohnungssuche/detail/1770-10002-2.html"

	offers, err := testClient(t, http.StatusOK, searchAnswer(2, 0, bad, validFlat())).Fetch(t.Context())
	if err != nil || !slices.Equal(keysOf(offers), []string{"1770-10002-2", "1770-10001-1"}) {
		t.Fatal("one bad flat stopped the check", keysOf(offers), err)
	}

	if _, err := (Parser{}).Parse(domain.SourceMessage{Payload: offers[0].Payload}); err == nil {
		t.Fatal("flat without a price accepted")
	}
}

func TestFetchReportsIncompleteListOnce(t *testing.T) {
	logs := recordLogs(t)
	short := searchAnswer(5, 2, validFlat())
	client := testClient(t, http.StatusOK, short, short, searchAnswer(3, 2, validFlat()), short)
	for i, want := range []int{1, 1, 1, 2} {
		offers, err := client.Fetch(t.Context())
		if err != nil || len(offers) != 1 {
			t.Fatal("incomplete list was not used", offers, err)
		}

		if got := strings.Count(logs.String(), "web source list is incomplete"); got != want {
			t.Fatalf("check %d: %d alerts, want %d", i, got, want)
		}
	}
}

func TestFetchFailures(t *testing.T) {
	for _, tc := range []struct {
		name   string
		status int
		body   string
		reason string
	}{
		{"http status", http.StatusServiceUnavailable, "down", "http_503"},
		{"forbidden", http.StatusForbidden, "", "http_403"},
		{"not json", http.StatusOK, "<html>", "invalid_json"},
		{"flats missing", http.StatusOK, `{"immocount":1}`, "invalid_json"},
		{"flats null", http.StatusOK, `{"immoobjects":null}`, "invalid_json"},
		{"flat not an object", http.StatusOK, `{"immoobjects":[1]}`, "invalid_json"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := testClient(t, tc.status, tc.body).Fetch(t.Context())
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

	client := &Client{url: server.URL, http: &http.Client{Timeout: 20 * time.Millisecond}}
	_, err := client.Fetch(t.Context())
	var sourceErr *domain.SourceError
	if !errors.As(err, &sourceErr) || sourceErr.Reason != "timeout" {
		t.Fatal("timeout not classified", err)
	}

	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := client.Fetch(ctx); !errors.Is(err, context.Canceled) {
		t.Fatal("cancel not returned", err)
	}
}

func TestNewClient(t *testing.T) {
	client := NewClient()
	if client.url != searchURL || client.http.Timeout != requestTimeout {
		t.Fatal("wrong client defaults")
	}
}
