package gesobau

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"testing"
	"time"

	"apartbot/internal/domain"
)

func testClient(t *testing.T, status int, body string) *Client {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		query := r.URL.Query()
		if r.Method != http.MethodGet || r.Header.Get("User-Agent") != userAgent || query.Get("resultAsJSON") != "1" ||
			query.Get("resultsPerPage") != "10000" || query.Get("befilter[0]") != "nutzungsart_stringS:WOHNEN" {
			w.WriteHeader(http.StatusBadRequest)
			return
		}

		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(server.Close)
	return &Client{url: server.URL, http: server.Client()}
}

// fixture has the form of a real answer with made-up flats.
func fixture(t *testing.T) string {
	t.Helper()
	data, err := os.ReadFile("testdata/search.json")
	if err != nil {
		t.Fatal(err)
	}

	return string(data)
}

func answer(t *testing.T, flats ...map[string]any) string {
	t.Helper()
	items := []map[string]any{}
	for _, raw := range flats {
		items = append(items, map[string]any{"raw": raw})
	}

	body, err := json.Marshal(items)
	if err != nil {
		t.Fatal(err)
	}

	return string(body)
}

func keysOf(offers []domain.WebOffer) []string {
	var keys []string
	for _, offer := range offers {
		keys = append(keys, offer.Key)
	}

	return keys
}

func TestFetchReadsAllFlats(t *testing.T) {
	offers, err := testClient(t, http.StatusOK, fixture(t)).Fetch(t.Context())
	want := []string{"10-00001-00002-1003", "10-00001-00002-1004", "10-00001-00002-1005"}
	if err != nil || !slices.Equal(keysOf(offers), want) {
		t.Fatal("wrong flats", keysOf(offers), err)
	}

	if _, err := parse(offers[0].Payload); err != nil {
		t.Fatal("payload does not fit the parser", err)
	}
}

func TestFetchSkipsOtherCitiesDuplicatesAndMissingNumbers(t *testing.T) {
	const object = "10-00001-00002-1003"
	body := answer(t,
		map[string]any{"objekt_nr_extern_stringS": object + "-11111111-2222-4333-8444-555555555555", "ort_stringS": "Berlin"},
		map[string]any{"objekt_nr_extern_stringS": object, "ort_stringS": "Berlin"},
		map[string]any{"objekt_nr_extern_stringS": "10-00001-00002-1004", "ort_stringS": "Potsdam"},
		map[string]any{"ort_stringS": "Berlin"},
	)
	offers, err := testClient(t, http.StatusOK, body).Fetch(t.Context())
	if err != nil || !slices.Equal(keysOf(offers), []string{object}) {
		t.Fatal("wrong flats", keysOf(offers), err)
	}
}

func TestFetchEmptySearch(t *testing.T) {
	offers, err := testClient(t, http.StatusOK, "[]").Fetch(t.Context())
	if err != nil || len(offers) != 0 {
		t.Fatal("empty search", offers, err)
	}
}

func TestFetchFailures(t *testing.T) {
	for _, tc := range []struct {
		name   string
		status int
		body   string
		reason string
	}{
		{"blocked", http.StatusForbidden, "", "http_403"},
		{"down", http.StatusServiceUnavailable, "[]", "http_503"},
		{"page instead of JSON", http.StatusOK, "<!DOCTYPE html>", "invalid_json"},
		{"null", http.StatusOK, "null", "invalid_json"},
		{"object", http.StatusOK, "{}", "invalid_json"},
		{"flat without data", http.StatusOK, `[{"uid":1}]`, "invalid_json"},
		{"changed fields", http.StatusOK, `[{"raw":{"number":"1"}}]`, "layout"},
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
	server := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
		case <-time.After(200 * time.Millisecond):
		}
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
