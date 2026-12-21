// Package covivio reads the Berlin flats of the Covivio object search.
package covivio

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"

	"apartbot/internal/domain"
)

const (
	// Name is the source key and the parser name.
	Name = "covivio"

	searchURL      = "https://www.covivio.immo/wp/wp-admin/admin-ajax.php?action=search_object_list"
	requestTimeout = 30 * time.Second
	maxBody        = 10 << 20
)

type answer struct {
	Success bool    `json:"success"`
	Data    *string `json:"data"`
}

type objectList struct {
	Objects *[]json.RawMessage `json:"objects"`
}

type objectHeader struct {
	ID        json.RawMessage `json:"id"`
	Objektart string          `json:"objektart"`
	Ort       string          `json:"ort"`
}

// Client reads all objects of the search in one request.
type Client struct {
	url  string
	http *http.Client
}

func NewClient() *Client {
	return &Client{url: searchURL, http: &http.Client{Timeout: requestTimeout}}
}

// Fetch returns every Berlin flat of the search, each once, with its raw JSON.
func (c *Client) Fetch(ctx context.Context) ([]domain.WebOffer, error) {
	objects, err := c.objects(ctx)
	if err != nil {
		return nil, err
	}

	var offers []domain.WebOffer
	seen := map[string]bool{}
	for _, raw := range objects {
		var header objectHeader
		if err := json.Unmarshal(raw, &header); err != nil {
			return nil, domain.NewSourceError("invalid_json", err)
		}

		if strings.TrimSpace(header.Objektart) != "wohnung" || strings.TrimSpace(header.Ort) != "Berlin" {
			continue
		}

		key, ok := objectID(header.ID)
		if !ok {
			slog.Error("web source offer skipped", "component", "websource", "source", Name, "reason", "missing_id")
			continue
		}

		if seen[key] {
			continue
		}

		seen[key] = true
		offers = append(offers, domain.WebOffer{Key: key, Payload: raw})
	}

	return offers, nil
}

func (c *Client) objects(ctx context.Context) ([]json.RawMessage, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, c.url, bytes.NewReader([]byte("{}")))
	if err != nil {
		return nil, err
	}

	request.Header.Set("Content-Type", "application/json")
	response, err := c.http.Do(request)
	if err != nil {
		return nil, networkError(ctx, err)
	}
	defer func() { _ = response.Body.Close() }()

	if response.StatusCode < 200 || response.StatusCode > 299 {
		return nil, domain.NewSourceError("http_"+strconv.Itoa(response.StatusCode), nil)
	}

	body, err := io.ReadAll(io.LimitReader(response.Body, maxBody))
	if err != nil {
		return nil, networkError(ctx, err)
	}

	var outer answer
	if err := json.Unmarshal(body, &outer); err != nil {
		return nil, domain.NewSourceError("invalid_json", err)
	}

	if !outer.Success || outer.Data == nil {
		return nil, domain.NewSourceError("invalid_json", errors.New("answer is not a success with data"))
	}

	var list objectList
	if err := json.Unmarshal([]byte(*outer.Data), &list); err != nil {
		return nil, domain.NewSourceError("invalid_json", err)
	}

	if list.Objects == nil {
		return nil, domain.NewSourceError("invalid_json", errors.New("missing objects"))
	}

	return *list.Objects, nil
}

// objectID returns the numeric id of an object as decimal text.
func objectID(raw json.RawMessage) (string, bool) {
	id, err := strconv.ParseUint(string(raw), 10, 64)
	if err != nil || id == 0 {
		return "", false
	}

	return strconv.FormatUint(id, 10), true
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
