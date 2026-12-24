package stadtundland

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strconv"
	"testing"
	"time"

	"apartbot/internal/domain"
)

type page struct {
	status int
	body   string
}

func testServer(t *testing.T, pages map[int]page) (*Client, *[]int) {
	t.Helper()
	var offsets []int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var request struct {
			Offset int `json:"offset"`
		}

		if r.Method != http.MethodPost || r.Header.Get("Content-Type") != "application/json" || json.NewDecoder(r.Body).Decode(&request) != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}

		offsets = append(offsets, request.Offset)
		answer, ok := pages[request.Offset]
		if !ok {
			answer = page{body: `{"data":[],"count":0}`}
		}

		if answer.status != 0 {
			w.WriteHeader(answer.status)
		}

		_, _ = w.Write([]byte(answer.body))
	}))
	t.Cleanup(server.Close)
	return &Client{url: server.URL, http: server.Client()}, &offsets
}

func fixture(t *testing.T, name string) string {
	t.Helper()
	data, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}

	return string(data)
}

func flatPage(count int, keys ...string) string {
	type item struct {
		Details map[string]string `json:"details"`
	}

	data := make([]item, 0, len(keys))
	for _, key := range keys {
		data = append(data, item{Details: map[string]string{"immoNumber": key, "immoType": "wohnung"}})
	}

	body, _ := json.Marshal(map[string]any{"data": data, "count": count})
	return string(body)
}

func keysOf(offers []domain.WebOffer) []string {
	keys := make([]string, 0, len(offers))
	for _, offer := range offers {
		keys = append(keys, offer.Key)
	}

	return keys
}

func TestFetchReadsAllPagesAndSkipsParking(t *testing.T) {
	pages := map[int]page{0: {body: fixture(t, "page-0.json")}, 60: {body: fixture(t, "page-60.json")}}
	for offset := 10; offset < 60; offset += 10 {
		keys := make([]string, 10)
		for i := range keys {
			keys[i] = "x/" + strconv.Itoa(offset+i)
		}

		pages[offset] = page{body: flatPage(68, keys...)}
	}

	client, offsets := testServer(t, pages)
	offers, err := client.Fetch(t.Context())
	if err != nil {
		t.Fatal(err)
	}

	if !slices.Equal(*offsets, []int{0, 10, 20, 30, 40, 50, 60}) || len(offers) != 7+50+1 {
		t.Fatal("wrong paging", *offsets, len(offers))
	}

	keys := keysOf(offers)
	if keys[0] != "1050/8119/00207" || keys[len(keys)-1] != "1001/5246/00216" || slices.Contains(keys, "1001/5147/42028") {
		t.Fatal("wrong flats", keys)
	}

	var payload offer
	if err := json.Unmarshal(offers[0].Payload, &payload); err != nil || payload.Costs.TotalRent != "607,17" {
		t.Fatal("raw offer JSON was not kept", string(offers[0].Payload))
	}
}

func TestFetchEmptySearch(t *testing.T) {
	client, offsets := testServer(t, map[int]page{0: {body: `{"data":[],"count":0}`}})
	offers, err := client.Fetch(t.Context())
	if err != nil || len(offers) != 0 || len(*offsets) != 1 {
		t.Fatal("empty search", offers, err)
	}
}

func TestFetchStopsAtEmptyPageWhenCountIsTooHigh(t *testing.T) {
	client, offsets := testServer(t, map[int]page{
		0: {body: flatPage(22, "a", "b")},
		2: {body: `{"data":[],"count":22}`},
	})
	offers, err := client.Fetch(t.Context())
	if err != nil || !slices.Equal(keysOf(offers), []string{"a", "b"}) || len(*offsets) != 2 {
		t.Fatal("offers lost when count is too high", keysOf(offers), err, *offsets)
	}
}

func TestFetchKeepsOfferMovedAcrossPagesOnce(t *testing.T) {
	client, _ := testServer(t, map[int]page{
		0: {body: flatPage(4, "a", "b")},
		2: {body: flatPage(4, "b", "c")},
	})
	offers, err := client.Fetch(t.Context())
	if err != nil || !slices.Equal(keysOf(offers), []string{"a", "b", "c"}) {
		t.Fatal("duplicate offer", keysOf(offers), err)
	}
}

func TestFetchSkipsFlatWithoutNumber(t *testing.T) {
	client, _ := testServer(t, map[int]page{0: {body: flatPage(2, "", "a")}})
	offers, err := client.Fetch(t.Context())
	if err != nil || !slices.Equal(keysOf(offers), []string{"a"}) {
		t.Fatal("flat without number", keysOf(offers), err)
	}
}

func TestFetchFailures(t *testing.T) {
	for _, tc := range []struct {
		name   string
		pages  map[int]page
		reason string
	}{
		{"http status", map[int]page{0: {status: http.StatusServiceUnavailable, body: "down"}}, "http_503"},
		{"redirect status", map[int]page{0: {status: http.StatusNotModified}}, "http_304"},
		{"invalid json", map[int]page{0: {body: "<html>"}}, "invalid_json"},
		{"missing count", map[int]page{0: {body: `{"data":[]}`}}, "invalid_json"},
		{"invalid offer", map[int]page{0: {body: `{"data":[1],"count":1}`}}, "invalid_json"},
		{"empty first page", map[int]page{0: {body: `{"data":[],"count":3}`}}, "short_page"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client, _ := testServer(t, tc.pages)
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
