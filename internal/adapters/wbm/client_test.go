package wbm

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"strings"
	"testing"

	"apartbot/internal/domain"
)

func searchHTML(t *testing.T) string {
	t.Helper()
	data, err := os.ReadFile("testdata/search.html")
	if err != nil {
		t.Fatal(err)
	}

	return string(data)
}

func testClient(t *testing.T, status int, body string) *Client {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.Header.Get("User-Agent") != userAgent {
			w.WriteHeader(http.StatusBadRequest)
			return
		}

		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(server.Close)

	return &Client{url: server.URL, http: server.Client()}
}

func TestFetchReadsFlats(t *testing.T) {
	client := testClient(t, http.StatusOK, searchHTML(t))
	offers, err := client.Fetch(t.Context())
	if err != nil || len(offers) != 2 || client.reportedMore {
		t.Fatal(len(offers), client.reportedMore, err)
	}

	var got offerPayload
	if err := json.Unmarshal(offers[1].Payload, &got); err != nil {
		t.Fatal(err)
	}

	want := offerPayload{ID: "50-100002/2/20", Title: "WBS 140 - 1,5-Zimmer-Wohnung", Address: "Musterweg 5a, 13591 Berlin",
		Properties: map[string]string{"Warmmiete": "499,49 €", "Größe": "38,00 m²", "Zimmer": "1,5"}, Features: []string{"Neubau", "WBS"}}
	if offers[1].Key != want.ID || !reflect.DeepEqual(got, want) {
		t.Fatalf("got %q %+v", offers[1].Key, got)
	}
}

func TestFetchSkipsFlatsWithoutIDAndRepeatedFlats(t *testing.T) {
	body := searchHTML(t)
	for name, id := range map[string]string{"missing": "", "repeated": "50-100001/1/10"} {
		client := testClient(t, http.StatusOK, strings.Replace(body, "50-100002/2/20", id, 1))
		offers, err := client.Fetch(t.Context())
		if err != nil || len(offers) != 1 || offers[0].Key != "50-100001/1/10" {
			t.Fatal(name, offers, err)
		}
	}
}

func TestFetchKeepsFirstPageOfLongerList(t *testing.T) {
	client := testClient(t, http.StatusOK, strings.Replace(searchHTML(t), "2 Mietwohnungen", "30 Mietwohnungen", 1))
	offers, err := client.Fetch(t.Context())
	if err != nil || len(offers) != 2 || !client.reportedMore {
		t.Fatal(len(offers), client.reportedMore, err)
	}
}

func TestFetchAcceptsEmptyList(t *testing.T) {
	for _, heading := range []string{"<h2>0 Mietwohnungen in Berlin</h2>", ""} {
		offers, err := testClient(t, http.StatusOK, `<form id="openimmo-search-form">`+heading+`</form>`).Fetch(t.Context())
		if err != nil || len(offers) != 0 {
			t.Fatal(heading, offers, err)
		}
	}
}

func TestFetchAcceptsNoOfferNotice(t *testing.T) {
	body := `<div class="openimmo-no-offer-avilable"><p>Leider haben wir derzeit keine verfügbaren Angebote.</p></div>`
	offers, err := testClient(t, http.StatusOK, body).Fetch(t.Context())
	if err != nil || len(offers) != 0 {
		t.Fatal(offers, err)
	}
}

func TestFetchFailures(t *testing.T) {
	for _, tc := range []struct {
		name   string
		status int
		body   string
		reason string
	}{
		{"refused", http.StatusForbidden, "", "http_403"},
		{"other page", http.StatusOK, "<h1>Wartung</h1>", "layout"},
		{"notice beside flats of another layout", http.StatusOK,
			`<div class="openimmo-no-offer-avilable"></div><div class="` + itemClass + `" data-id="1"></div>`, "layout"},
		{"changed flat layout", http.StatusOK, strings.ReplaceAll(searchHTML(t), itemClass, "other"), "layout"},
	} {
		_, err := testClient(t, tc.status, tc.body).Fetch(t.Context())
		var failure *domain.SourceError
		if !errors.As(err, &failure) || failure.Reason != tc.reason {
			t.Fatal(tc.name, err)
		}
	}
}
