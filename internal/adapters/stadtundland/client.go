// Package stadtundland reads the flats of the STADT UND LAND apartment search.
package stadtundland

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"strconv"
	"time"

	"apartbot/internal/domain"
)

const (
	// Name is the source key and the parser name.
	Name = "stadtundland"

	searchURL      = "https://d2396ha8oiavw0.cloudfront.net/sul-main/immoSearch"
	requestTimeout = 30 * time.Second
	maxPages       = 200
	maxBody        = 10 << 20
)

type searchPage struct {
	Data  []json.RawMessage `json:"data"`
	Count *int              `json:"count"`
}

type offerHeader struct {
	Details struct {
		ImmoNumber string `json:"immoNumber"`
		ImmoType   string `json:"immoType"`
	} `json:"details"`
}

// Client reads all offers of the search API page by page.
type Client struct {
	url  string
	http *http.Client
}

func NewClient() *Client {
	return &Client{url: searchURL, http: &http.Client{Timeout: requestTimeout}}
}

// Fetch returns every flat of the search, each once, with its raw JSON.
func (c *Client) Fetch(ctx context.Context) ([]domain.WebOffer, error) {
	var offers []domain.WebOffer
	seen := map[string]bool{}
	total := -1
	offset := 0
	for range maxPages {
		page, err := c.page(ctx, offset)
		if err != nil {
			return nil, err
		}

		if total < 0 {
			total = *page.Count
		}

		if len(page.Data) == 0 {
			if offset < total {
				return nil, domain.NewSourceError("short_page", fmt.Errorf("empty page at offset %d of %d", offset, total))
			}

			return offers, nil
		}

		for _, raw := range page.Data {
			var header offerHeader
			if err := json.Unmarshal(raw, &header); err != nil {
				return nil, domain.NewSourceError("invalid_json", err)
			}

			if header.Details.ImmoType != "wohnung" {
				continue
			}

			key := header.Details.ImmoNumber
			if key == "" {
				slog.Error("web source offer skipped", "component", "websource", "source", Name, "reason", "missing_id")
				continue
			}

			if seen[key] {
				continue
			}

			seen[key] = true
			offers = append(offers, domain.WebOffer{Key: key, Payload: raw})
		}

		offset += len(page.Data)
		if offset >= total {
			return offers, nil
		}
	}

	return nil, domain.NewSourceError("too_many_pages", nil)
}

func (c *Client) page(ctx context.Context, offset int) (searchPage, error) {
	body, err := json.Marshal(map[string]int{"offset": offset})
	if err != nil {
		return searchPage{}, err
	}

	request, err := http.NewRequestWithContext(ctx, http.MethodPost, c.url, bytes.NewReader(body))
	if err != nil {
		return searchPage{}, err
	}

	request.Header.Set("Content-Type", "application/json")
	response, err := c.http.Do(request)
	if err != nil {
		return searchPage{}, networkError(ctx, err)
	}
	defer func() { _ = response.Body.Close() }()

	if response.StatusCode < 200 || response.StatusCode > 299 {
		return searchPage{}, domain.NewSourceError("http_"+strconv.Itoa(response.StatusCode), nil)
	}

	data, err := io.ReadAll(io.LimitReader(response.Body, maxBody))
	if err != nil {
		return searchPage{}, networkError(ctx, err)
	}

	var page searchPage
	if err := json.Unmarshal(data, &page); err != nil || page.Count == nil || *page.Count < 0 {
		if err == nil {
			err = errors.New("missing count")
		}

		return searchPage{}, domain.NewSourceError("invalid_json", err)
	}

	return page, nil
}

func networkError(ctx context.Context, err error) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}

	var timeout net.Error
	if errors.As(err, &timeout) && timeout.Timeout() {
		return domain.NewSourceError("timeout", err)
	}

	return domain.NewSourceError("network", err)
}
