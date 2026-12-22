package berlinovo

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"testing"

	"apartbot/internal/domain"
)

func testClient(t *testing.T, status int, body string) *Client {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/de/json/apartments" || r.Header.Get("User-Agent") != userAgent {
			w.WriteHeader(http.StatusBadRequest)
			return
		}

		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(server.Close)
	return &Client{url: server.URL + "/de/json/apartments", http: server.Client()}
}

func fixture(t *testing.T) string {
	t.Helper()
	data, err := os.ReadFile("testdata/apartments.json")
	if err != nil {
		t.Fatal(err)
	}

	return string(data)
}

func keys(offers []domain.WebOffer) []string {
	var keys []string
	for _, offer := range offers {
		keys = append(keys, offer.Key)
	}

	return keys
}

func TestClientReadsAllFlats(t *testing.T) {
	offers, err := testClient(t, http.StatusOK, fixture(t)).Fetch(t.Context())
	want := []string{"/wohnung-id/1111-2222-3", "/wohnung-id/1111-2222-4z", "/wohnung-id/1111-2222", "/node/12345"}
	if err != nil || !slices.Equal(keys(offers), want) {
		t.Fatal(keys(offers), err)
	}

	for _, offer := range offers {
		if _, err := (Parser{}).Parse(domain.SourceMessage{Payload: offer.Payload}); err != nil {
			t.Errorf("%s: %v", offer.Key, err)
		}
	}
}

func TestClientSkipsRepeatedAndUnusableFlats(t *testing.T) {
	body := `[{"url":"/node/1"},{"url":"/node/1"},{"url":""},{},{"url":"//example.com/x"},{"url":"https://example.com"},{"url":"/node/2"}]`
	offers, err := testClient(t, http.StatusOK, body).Fetch(t.Context())
	if err != nil || !slices.Equal(keys(offers), []string{"/node/1", "/node/2"}) {
		t.Fatal(keys(offers), err)
	}
}

func TestClientAcceptsEmptyList(t *testing.T) {
	offers, err := testClient(t, http.StatusOK, "[]").Fetch(t.Context())
	if err != nil || len(offers) != 0 {
		t.Fatal(offers, err)
	}
}

func TestClientFailures(t *testing.T) {
	for _, tc := range []struct {
		name   string
		status int
		body   string
		reason string
	}{
		{"refused", http.StatusForbidden, "", "http_403"},
		{"server error", http.StatusServiceUnavailable, "", "http_503"},
		{"HTML", http.StatusOK, "<html></html>", "invalid_json"},
		{"null", http.StatusOK, "null", "invalid_json"},
		{"object", http.StatusOK, "{}", "invalid_json"},
		{"bad item", http.StatusOK, `[1]`, "invalid_json"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := testClient(t, tc.status, tc.body).Fetch(t.Context())
			var failure *domain.SourceError
			if !errors.As(err, &failure) || failure.Reason != tc.reason {
				t.Fatal("wrong error", err)
			}
		})
	}
}

func TestClientNetworkErrors(t *testing.T) {
	client := testClient(t, http.StatusOK, "[]")
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := client.Fetch(ctx); !errors.Is(err, context.Canceled) {
		t.Fatal("cancelled context lost", err)
	}

	client.url = "http://127.0.0.1:1/"
	var failure *domain.SourceError
	if _, err := client.Fetch(t.Context()); !errors.As(err, &failure) || failure.Reason != "network" {
		t.Fatal("wrong error", err)
	}
}

func TestNewClient(t *testing.T) {
	client := NewClient()
	if client.url != listURL || client.http.Timeout != requestTimeout {
		t.Fatal("wrong client", client)
	}
}
