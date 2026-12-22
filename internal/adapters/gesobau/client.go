// Package gesobau reads the flats of the GESOBAU flat search.
package gesobau

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"apartbot/internal/domain"
)

const (
	// Name is the source key and the parser name.
	Name = "gesobau"

	searchURL      = "https://www.gesobau.de/mieten/wohnungssuche/"
	userAgent      = "Wohnzilla (+https://github.com/imbpp123/ai-apartbot)"
	requestTimeout = 30 * time.Second
	maxBody        = 10 << 20
)

// searchQuery is the query that the map of the flat search page sends. The
// answer holds all flats, so there is no paging.
var searchQuery = url.Values{
	"resultsPerPage": {"10000"},
	"resultsPage":    {"0"},
	"resultAsJSON":   {"1"},
	"befilter[0]":    {"nutzungsart_stringS:WOHNEN"},
	"befilter[1]":    {`kanal_stringM:("Service" OR "Senioren Kachel" OR "Bestand" OR "Studierende" OR "Neubau Kachel")`},
}.Encode()

type searchItem struct {
	Raw json.RawMessage `json:"raw"`
}

type flatHeader struct {
	Object string `json:"objekt_nr_extern_stringS"`
	City   string `json:"ort_stringS"`
}

// Client reads all flats of the search in one request.
type Client struct {
	url  string
	http *http.Client
}

func NewClient() *Client {
	return &Client{url: searchURL, http: &http.Client{Timeout: requestTimeout}}
}

// Fetch returns every Berlin flat of the search, each once, with its raw JSON.
func (c *Client) Fetch(ctx context.Context) ([]domain.WebOffer, error) {
	items, err := c.items(ctx)
	if err != nil {
		return nil, err
	}

	var offers []domain.WebOffer
	seen := map[string]bool{}
	for _, item := range items {
		var header flatHeader
		if err := json.Unmarshal(item.Raw, &header); err != nil {
			return nil, domain.NewSourceError("invalid_json", err)
		}

		key, _, ok := domain.GesobauObject(strings.TrimSpace(header.Object))
		if !ok {
			slog.Error("web source offer skipped", "component", "websource", "source", Name, "reason", "missing_id")
			continue
		}

		if strings.TrimSpace(header.City) != "Berlin" || seen[key] {
			continue
		}

		seen[key] = true
		offers = append(offers, domain.WebOffer{Key: key, Payload: item.Raw})
	}

	if len(items) > 0 && len(seen) == 0 {
		return nil, domain.NewSourceError("layout", errors.New("no readable Berlin flat"))
	}

	return offers, nil
}

func (c *Client) items(ctx context.Context) ([]searchItem, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, c.url+"?"+searchQuery, nil)
	if err != nil {
		return nil, err
	}

	request.Header.Set("User-Agent", userAgent)
	response, err := c.http.Do(request)
	if err != nil {
		return nil, domain.NewNetworkError(ctx, err)
	}
	defer func() { _ = response.Body.Close() }()

	if response.StatusCode < 200 || response.StatusCode > 299 {
		return nil, domain.NewSourceError("http_"+strconv.Itoa(response.StatusCode), nil)
	}

	body, err := io.ReadAll(io.LimitReader(response.Body, maxBody))
	if err != nil {
		return nil, domain.NewNetworkError(ctx, err)
	}

	var items []searchItem
	if err := json.Unmarshal(body, &items); err != nil {
		return nil, domain.NewSourceError("invalid_json", err)
	}

	if items == nil {
		return nil, domain.NewSourceError("invalid_json", errors.New("answer is not a list"))
	}

	return items, nil
}
