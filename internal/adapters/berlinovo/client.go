// Package berlinovo reads the flats of the berlinovo apartment list.
package berlinovo

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"regexp"
	"strconv"
	"time"

	"apartbot/internal/domain"
)

const (
	// Name is the source key and the parser name.
	Name = "berlinovo"

	listURL        = "https://www.berlinovo.de/de/json/apartments"
	userAgent      = "Wohnzilla (+https://github.com/imbpp123/ai-apartbot)"
	requestTimeout = 30 * time.Second
	maxBody        = 10 << 20
)

// pathPattern matches exposé paths such as "/wohnung-id/1111-2222-3" and
// "/node/12345". The path is the only stable ID of a flat in the list.
var pathPattern = regexp.MustCompile(`^(/[A-Za-z0-9_-]+)+$`)

type flatHeader struct {
	Path string `json:"url"`
}

// Client reads all flats in one request.
type Client struct {
	url  string
	http *http.Client
}

func NewClient() *Client {
	return &Client{url: listURL, http: &http.Client{Timeout: requestTimeout}}
}

// Fetch returns every flat of the list, each once, with its raw JSON.
func (c *Client) Fetch(ctx context.Context) ([]domain.WebOffer, error) {
	flats, err := c.flats(ctx)
	if err != nil {
		return nil, err
	}

	var offers []domain.WebOffer
	seen := map[string]bool{}
	for _, raw := range flats {
		var header flatHeader
		if err := json.Unmarshal(raw, &header); err != nil {
			return nil, domain.NewSourceError("invalid_json", err)
		}

		if !pathPattern.MatchString(header.Path) {
			slog.Error("web source offer skipped", "component", "websource", "source", Name, "reason", "missing_id")
			continue
		}

		if seen[header.Path] {
			continue
		}

		seen[header.Path] = true
		offers = append(offers, domain.WebOffer{Key: header.Path, Payload: raw})
	}

	return offers, nil
}

func (c *Client) flats(ctx context.Context) ([]json.RawMessage, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, c.url, nil)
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

	var flats []json.RawMessage
	if err := json.Unmarshal(body, &flats); err != nil {
		return nil, domain.NewSourceError("invalid_json", err)
	}

	if flats == nil {
		return nil, domain.NewSourceError("invalid_json", errors.New("answer is not a list"))
	}

	return flats, nil
}
