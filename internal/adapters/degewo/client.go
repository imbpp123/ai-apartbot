// Package degewo reads the Berlin flats of the degewo flat search.
package degewo

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"strconv"
	"strings"
	"time"

	"apartbot/internal/domain"
)

const (
	// Name is the source key and the parser name.
	Name = "degewo"

	siteURL        = "https://www.degewo.de"
	searchPath     = "/immosuche"
	numberPath     = "/de/properties/"
	userAgent      = "Wohnzilla (+https://github.com/imbpp123/ai-apartbot)"
	requestTimeout = 30 * time.Second
	requestPause   = time.Second
	alertFailures  = 3
	maxPages       = 100
	maxBody        = 10 << 20
)

// offerPayload is the JSON that the client stores for one flat and that the
// parser reads. Details holds the values of the list, such as "Warmmiete".
type offerPayload struct {
	ID      string            `json:"id"`
	Details map[string]string `json:"details"`
	Address string            `json:"address"`
	Link    string            `json:"link"`
}

// expose is the part of a flat that only its own page shows.
type expose struct {
	address string
	link    string
}

// Client reads all pages of the flat search. The list shows no postal code, so
// the client also reads the page of each flat once and keeps the result in
// memory. One goroutine calls Fetch.
type Client struct {
	site     string
	http     *http.Client
	wait     func(context.Context, time.Duration) error
	exposes  map[string]expose
	failures map[string]int
}

func NewClient() *Client {
	return &Client{site: siteURL, http: &http.Client{Timeout: requestTimeout}, wait: wait,
		exposes: map[string]expose{}, failures: map[string]int{}}
}

// Fetch returns every listed Berlin flat once. A flat whose own page cannot be
// read comes without payload, so it only counts as still listed.
func (c *Client) Fetch(ctx context.Context) ([]domain.WebOffer, error) {
	// The search can keep its state in a session, so each check starts a new one.
	jar, err := cookiejar.New(nil)
	if err != nil {
		return nil, err
	}

	c.http.Jar = jar
	items, err := c.list(ctx)
	if err != nil {
		return nil, err
	}

	var offers []domain.WebOffer
	listed := map[string]bool{}
	for _, item := range items {
		listed[item.id] = true
		found, ok := c.exposes[item.id]
		if !ok {
			found, ok, err = c.readExpose(ctx, item)
			if err != nil {
				return nil, err
			}
		}

		if !ok {
			offers = append(offers, domain.WebOffer{Key: item.id})
			continue
		}

		// degewo also lists flats in the towns around Berlin.
		if !berlinPattern.MatchString(found.address) {
			continue
		}

		payload, err := json.Marshal(offerPayload{ID: item.id, Details: item.details, Address: found.address, Link: found.link})
		if err != nil {
			return nil, err
		}

		offers = append(offers, domain.WebOffer{Key: item.id, Payload: payload})
	}

	c.forgetUnlisted(listed)
	return offers, nil
}

// list reads the search page by page. Page links carry a checksum of the site,
// so the client follows the link to the next page and does not build it.
func (c *Client) list(ctx context.Context) ([]listItem, error) {
	var items []listItem
	seen := map[string]bool{}
	next := searchPath
	for range maxPages {
		data, err := c.get(ctx, c.site+next)
		if err != nil {
			return nil, err
		}

		page, err := readList(data)
		if err != nil {
			return nil, err
		}

		for _, item := range page.items {
			if seen[item.id] {
				continue
			}

			seen[item.id] = true
			items = append(items, item)
		}

		if page.next == "" {
			return items, nil
		}

		next = page.next
	}

	return nil, domain.NewSourceError("too_many_pages", nil)
}

// readExpose reads the page of one flat. It prefers the link with the flat
// number, because inberlinwohnen.de uses the same link and a user then gets the
// flat only once. For a flat that was listed before, that link can show the old,
// deactivated offer; then the link of the list is used. Other failures do not
// change the link: they are counted and logged, and give ok false. Only a stopped
// context and a refusal of the site return an error.
func (c *Client) readExpose(ctx context.Context, item listItem) (expose, bool, error) {
	var failure error
	for _, path := range []string{numberPath + url.PathEscape(strings.ReplaceAll(item.id, ".", "-")) + ".html", item.path} {
		data, err := c.get(ctx, c.site+path)
		if ctx.Err() != nil {
			return expose{}, false, ctx.Err()
		}

		var address string
		if err == nil {
			address, err = readAddress(data, item.id)
		}

		if err != nil {
			failure = err
			switch failureReason(err) {
			case "inactive_offer", "wrong_flat", "http_404":
				continue
			case "http_403", "http_429":
				return expose{}, false, err
			}

			break
		}

		delete(c.failures, item.id)
		c.exposes[item.id] = expose{address: address, link: siteURL + path}
		return c.exposes[item.id], true, nil
	}

	c.failures[item.id]++
	reason := failureReason(failure)
	slog.Warn("web source exposé read failed", "component", "websource", "source", Name, "reason", reason)
	if c.failures[item.id] == alertFailures {
		slog.Error("web source exposé read failed three times", "component", "websource", "source", Name, "reason", reason)
	}

	return expose{}, false, nil
}

func (c *Client) forgetUnlisted(listed map[string]bool) {
	for id := range c.exposes {
		if !listed[id] {
			delete(c.exposes, id)
		}
	}

	for id := range c.failures {
		if !listed[id] {
			delete(c.failures, id)
		}
	}
}

// get reads one page after a short pause.
func (c *Client) get(ctx context.Context, address string) (string, error) {
	if err := c.wait(ctx, requestPause); err != nil {
		return "", err
	}

	request, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return "", err
	}

	request.Header.Set("User-Agent", userAgent)
	response, err := c.http.Do(request)
	if err != nil {
		return "", domain.NewNetworkError(ctx, err)
	}
	defer func() { _ = response.Body.Close() }()

	if response.StatusCode < 200 || response.StatusCode > 299 {
		return "", domain.NewSourceError("http_"+strconv.Itoa(response.StatusCode), nil)
	}

	data, err := io.ReadAll(io.LimitReader(response.Body, maxBody))
	if err != nil {
		return "", domain.NewNetworkError(ctx, err)
	}

	return string(data), nil
}

func failureReason(err error) string {
	var sourceErr *domain.SourceError
	if errors.As(err, &sourceErr) {
		return sourceErr.Reason
	}

	return "network"
}

func wait(ctx context.Context, delay time.Duration) error {
	timer := time.NewTimer(delay)
	defer timer.Stop()

	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}
