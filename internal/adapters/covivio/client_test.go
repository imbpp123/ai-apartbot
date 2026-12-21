package covivio

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"testing"
	"time"

	"apartbot/internal/domain"
)

type reply struct {
	status int
	body   string
}

func testServer(t *testing.T, answer reply) (*Client, *int) {
	t.Helper()
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		if r.Method != http.MethodPost || r.Header.Get("Content-Type") != "application/json" || string(body) != "{}" ||
			r.URL.Query().Get("action") != "search_object_list" {
			w.WriteHeader(http.StatusBadRequest)
			return
		}

		calls++
		if answer.status != 0 {
			w.WriteHeader(answer.status)
		}

		_, _ = w.Write([]byte(answer.body))
	}))
	t.Cleanup(server.Close)
	return &Client{url: server.URL + "/wp/wp-admin/admin-ajax.php?action=search_object_list", http: server.Client()}, &calls
}

func fixture(t *testing.T) string {
	t.Helper()
	data, err := os.ReadFile("testdata/search.json")
	if err != nil {
		t.Fatal(err)
	}

	return string(data)
}

// searchAnswer wraps objects the way the endpoint does: data is JSON text.
func searchAnswer(objects ...any) string {
	if objects == nil {
		objects = []any{}
	}

	inner, _ := json.Marshal(map[string]any{"merkmale": map[string]any{}, "objects": objects})
	body, _ := json.Marshal(map[string]any{"success": true, "data": string(inner)})
	return string(body)
}

func flat(id any) map[string]any {
	return map[string]any{"id": id, "objektart": "wohnung", "ort": "Berlin"}
}

func keysOf(offers []domain.WebOffer) []string {
	keys := make([]string, 0, len(offers))
	for _, offer := range offers {
		keys = append(keys, offer.Key)
	}

	return keys
}

func TestFetchKeepsOnlyBerlinFlats(t *testing.T) {
	client, calls := testServer(t, reply{body: fixture(t)})
	offers, err := client.Fetch(t.Context())
	if err != nil {
		t.Fatal(err)
	}

	want := []string{"2022125", "2021784", "2021907", "2023526", "2023879", "2024019", "2022241", "2024059", "2023695", "2022331"}
	if *calls != 1 || !slices.Equal(keysOf(offers), want) {
		t.Fatal("wrong flats", *calls, keysOf(offers))
	}

	var payload object
	if err := json.Unmarshal(offers[8].Payload, &payload); err != nil || payload.WarmRent != "1.203,19" || payload.Rooms != "2" {
		t.Fatal("raw object JSON was not kept", string(offers[8].Payload))
	}
}

func TestFetchEmptySearch(t *testing.T) {
	client, _ := testServer(t, reply{body: searchAnswer()})
	offers, err := client.Fetch(t.Context())
	if err != nil || len(offers) != 0 {
		t.Fatal("empty search", offers, err)
	}
}

func TestFetchKeepsDuplicateOnce(t *testing.T) {
	client, _ := testServer(t, reply{body: searchAnswer(flat(1), flat(2), flat(1))})
	offers, err := client.Fetch(t.Context())
	if err != nil || !slices.Equal(keysOf(offers), []string{"1", "2"}) {
		t.Fatal("duplicate object", keysOf(offers), err)
	}
}

func TestFetchSkipsFlatWithoutNumericID(t *testing.T) {
	noID := map[string]any{"objektart": "wohnung", "ort": "Berlin"}
	client, _ := testServer(t, reply{body: searchAnswer(noID, flat("abc"), flat(nil), flat(1.5), flat(3))})
	offers, err := client.Fetch(t.Context())
	if err != nil || !slices.Equal(keysOf(offers), []string{"3"}) {
		t.Fatal("flat without id", keysOf(offers), err)
	}
}

func TestFetchTrimsTypeAndCity(t *testing.T) {
	object := map[string]any{"id": 7, "objektart": " wohnung ", "ort": "Berlin "}
	client, _ := testServer(t, reply{body: searchAnswer(object)})
	offers, err := client.Fetch(t.Context())
	if err != nil || !slices.Equal(keysOf(offers), []string{"7"}) {
		t.Fatal("trimmed flat not kept", keysOf(offers), err)
	}
}

func TestFetchFailures(t *testing.T) {
	for _, tc := range []struct {
		name   string
		answer reply
		reason string
	}{
		{"http status", reply{status: http.StatusServiceUnavailable, body: "down"}, "http_503"},
		{"redirect status", reply{status: http.StatusNotModified}, "http_304"},
		{"outer not json", reply{body: "<html>"}, "invalid_json"},
		{"not success", reply{body: `{"success":false,"data":"{\"objects\":[]}"}`}, "invalid_json"},
		{"data missing", reply{body: `{"success":true}`}, "invalid_json"},
		{"data not a string", reply{body: `{"success":true,"data":{"objects":[]}}`}, "invalid_json"},
		{"inner not json", reply{body: `{"success":true,"data":"<p>Fehler</p>"}`}, "invalid_json"},
		{"objects missing", reply{body: `{"success":true,"data":"{\"merkmale\":{}}"}`}, "invalid_json"},
		{"objects null", reply{body: `{"success":true,"data":"{\"objects\":null}"}`}, "invalid_json"},
		{"object not an object", reply{body: `{"success":true,"data":"{\"objects\":[1]}"}`}, "invalid_json"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client, _ := testServer(t, tc.answer)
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

	client := &Client{url: server.URL, http: &http.Client{Timeout: 20 * time.Millisecond}}
	_, err := client.Fetch(t.Context())
	var sourceErr *domain.SourceError
	if !errors.As(err, &sourceErr) || sourceErr.Reason != "timeout" {
		t.Fatal("timeout not classified", err)
	}

	client = &Client{url: "http://127.0.0.1:1", http: &http.Client{}}
	if _, err := client.Fetch(t.Context()); !errors.As(err, &sourceErr) || sourceErr.Reason != "network" {
		t.Fatal("network error not classified", err)
	}
}

func TestFetchStopsOnCancel(t *testing.T) {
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

	client := &Client{url: server.URL, http: server.Client()}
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
