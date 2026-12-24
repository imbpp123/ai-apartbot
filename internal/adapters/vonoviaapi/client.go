// Package vonoviaapi reads the flat search API that Vonovia and Deutsche
// Wohnen share. Each source package creates its own Client for its site.
package vonoviaapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"apartbot/internal/domain"
)

const (
	tokenPath      = "/api/real-estate/search-token"
	tokenHeader    = "X-VON-Search-Token"
	userAgent      = "Wohnzilla (+https://github.com/imbpp123/ai-apartbot)"
	pageLimit      = 50
	requestTimeout = 30 * time.Second
	exposePause    = time.Second
	alertFailures  = 3
	maxPages       = 200
	maxBody        = 10 << 20
)

// Site describes one website that serves the shared API.
type Site struct {
	Source     string
	Host       string
	ListPath   string
	DataSet    string
	ExposePath string
}

var Vonovia = Site{
	Source:     "vonovia",
	Host:       "https://www.vonovia.de",
	ListPath:   "/api/real-estate/list",
	ExposePath: "/zuhause-finden/immobilien/",
}

var DeutscheWohnen = Site{
	Source:     "deutschewohnen",
	Host:       "https://www.deutsche-wohnen.com",
	ListPath:   "/api/deuwo-real-estate/list",
	DataSet:    "deuwo",
	ExposePath: "/mieten/mietangebote/",
}

// ExposeURL is the public page of one flat.
func ExposeURL(site Site, slug string) string {
	return site.Host + site.ExposePath + url.PathEscape(slug)
}

// Payload is the offer that the client hands to the parser: the raw list item
// and the Warmmiete text from the exposé page, for example "1.773,13".
type Payload struct {
	Item      json.RawMessage `json:"item"`
	Warmmiete string          `json:"warmmiete"`
}

type listPage struct {
	Paging struct {
		Info struct {
			Count *int `json:"count"`
		} `json:"info"`
	} `json:"paging"`
	Results []json.RawMessage `json:"results"`
}

type itemHeader struct {
	ID   string `json:"wrk_id"`
	Slug string `json:"slug"`
}

type listItem struct {
	header itemHeader
	raw    json.RawMessage
}

// Client reads all Berlin flats of one site. It keeps the Warmmiete of each
// listed flat in memory, so it reads each exposé page only once.
type Client struct {
	site      Site
	host      string
	http      *http.Client
	timeout   time.Duration
	pause     time.Duration
	warmmiete map[string]string
	failures  map[string]int
}

// NewClient creates a client for the site. A nil httpClient uses a default
// client. Each request stops after 30 seconds with any client.
func NewClient(site Site, httpClient *http.Client) *Client {
	if httpClient == nil {
		httpClient = &http.Client{}
	}

	return &Client{site: site, host: site.Host, http: httpClient, timeout: requestTimeout, pause: exposePause,
		warmmiete: map[string]string{}, failures: map[string]int{}}
}

// Fetch returns every listed flat once. A flat whose exposé page cannot be
// read comes without payload, so it only counts as still listed.
func (c *Client) Fetch(ctx context.Context) ([]domain.WebOffer, error) {
	token, err := c.token(ctx)
	if err != nil {
		return nil, err
	}

	items, err := c.list(ctx, token)
	if err != nil {
		return nil, err
	}

	offers := make([]domain.WebOffer, 0, len(items))
	listed := map[string]bool{}
	reads := 0
	for _, item := range items {
		key := item.header.ID
		listed[key] = true
		warmmiete, ok := c.warmmiete[key]
		if !ok && item.header.Slug != "" {
			if reads > 0 {
				if err := sleep(ctx, c.pause); err != nil {
					return nil, err
				}
			}

			reads++
			warmmiete, ok, err = c.readExpose(ctx, key, item.header.Slug)
			if err != nil {
				return nil, err
			}

			if !ok {
				offers = append(offers, domain.WebOffer{Key: key})
				continue
			}
		}

		payload, err := json.Marshal(Payload{Item: item.raw, Warmmiete: warmmiete})
		if err != nil {
			return nil, err
		}

		offers = append(offers, domain.WebOffer{Key: key, Payload: payload})
	}

	c.forgetUnlisted(listed)
	return offers, nil
}

func (c *Client) token(ctx context.Context) (string, error) {
	data, err := c.get(ctx, c.host+tokenPath, "")
	if err != nil {
		return "", err
	}

	var answer struct {
		Token string `json:"token"`
	}

	if err := json.Unmarshal(data, &answer); err != nil || answer.Token == "" {
		if err == nil {
			err = errors.New("missing token")
		}

		return "", domain.NewSourceError("invalid_json", err)
	}

	return answer.Token, nil
}

func (c *Client) list(ctx context.Context, token string) ([]listItem, error) {
	var items []listItem
	seen := map[string]bool{}
	total := -1
	offset := 0
	for range maxPages {
		page, err := c.page(ctx, token, offset)
		if err != nil {
			return nil, err
		}

		if total < 0 {
			total = *page.Paging.Info.Count
		}

		if len(page.Results) == 0 {
			if offset == 0 && total > 0 {
				return nil, domain.NewSourceError("short_page", fmt.Errorf("empty first page of %d", total))
			}

			// The site can report more flats than it returns. Keep what was read.
			if offset < total {
				slog.Warn("web source list is incomplete", "component", "websource", "source", c.site.Source, "count", total, "read", offset)
			}

			return items, nil
		}

		for _, raw := range page.Results {
			var header itemHeader
			if err := json.Unmarshal(raw, &header); err != nil {
				return nil, domain.NewSourceError("invalid_json", err)
			}

			if header.ID == "" {
				slog.Error("web source offer skipped", "component", "websource", "source", c.site.Source, "reason", "missing_id")
				continue
			}

			if seen[header.ID] {
				continue
			}

			seen[header.ID] = true
			items = append(items, listItem{header: header, raw: raw})
		}

		offset += len(page.Results)
		if offset >= total {
			return items, nil
		}
	}

	return nil, domain.NewSourceError("too_many_pages", nil)
}

func (c *Client) page(ctx context.Context, token string, offset int) (listPage, error) {
	query := url.Values{}
	if c.site.DataSet != "" {
		query.Set("dataSet", c.site.DataSet)
	}

	query.Set("rentType", "miete")
	query.Set("city", "Berlin")
	query.Set("immoType", "wohnung")
	query.Set("limit", strconv.Itoa(pageLimit))
	query.Set("offset", strconv.Itoa(offset))
	data, err := c.get(ctx, c.host+c.site.ListPath+"?"+query.Encode(), token)
	if err != nil {
		return listPage{}, err
	}

	var page listPage
	if err := json.Unmarshal(data, &page); err != nil || page.Paging.Info.Count == nil || *page.Paging.Info.Count < 0 {
		if err == nil {
			err = errors.New("missing count")
		}

		return listPage{}, domain.NewSourceError("invalid_json", err)
	}

	return page, nil
}

// readExpose returns the Warmmiete of one flat. A page failure is counted and
// logged, and gives ok false. Only a stopped context returns an error.
func (c *Client) readExpose(ctx context.Context, key, slug string) (string, bool, error) {
	warmmiete := ""
	data, err := c.get(ctx, c.host+c.site.ExposePath+url.PathEscape(slug), "")
	if err == nil {
		var found bool
		warmmiete, found = Warmmiete(string(data))
		if !found {
			err = domain.NewSourceError("no_warmmiete", nil)
		}
	}

	if ctx.Err() != nil {
		return "", false, ctx.Err()
	}

	if err != nil {
		c.failures[key]++
		reason := failureReason(err)
		slog.Warn("web source exposé read failed", "component", "websource", "source", c.site.Source, "reason", reason)
		if c.failures[key] == alertFailures {
			slog.Error("web source exposé read failed three times", "component", "websource", "source", c.site.Source, "reason", reason)
		}

		return "", false, nil
	}

	delete(c.failures, key)
	c.warmmiete[key] = warmmiete
	return warmmiete, true, nil
}

func (c *Client) forgetUnlisted(listed map[string]bool) {
	for key := range c.warmmiete {
		if !listed[key] {
			delete(c.warmmiete, key)
		}
	}

	for key := range c.failures {
		if !listed[key] {
			delete(c.failures, key)
		}
	}
}

func (c *Client) get(ctx context.Context, address, token string) ([]byte, error) {
	requestCtx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()

	request, err := http.NewRequestWithContext(requestCtx, http.MethodGet, address, nil)
	if err != nil {
		return nil, err
	}

	request.Header.Set("User-Agent", userAgent)
	if token != "" {
		request.Header.Set(tokenHeader, token)
	}

	response, err := c.http.Do(request)
	if err != nil {
		return nil, domain.NewNetworkError(ctx, err)
	}
	defer func() { _ = response.Body.Close() }()

	if response.StatusCode < 200 || response.StatusCode > 299 {
		return nil, domain.NewSourceError("http_"+strconv.Itoa(response.StatusCode), nil)
	}

	data, err := io.ReadAll(io.LimitReader(response.Body, maxBody))
	if err != nil {
		return nil, domain.NewNetworkError(ctx, err)
	}

	return data, nil
}

func sleep(ctx context.Context, pause time.Duration) error {
	timer := time.NewTimer(pause)
	defer timer.Stop()

	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

func failureReason(err error) string {
	var sourceErr *domain.SourceError
	if errors.As(err, &sourceErr) {
		return sourceErr.Reason
	}

	return "network"
}
