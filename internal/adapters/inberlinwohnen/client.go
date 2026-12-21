// Package inberlinwohnen reads the flats of the flat finder of
// inberlinwohnen.de, which lists the free flats of all seven municipal
// housing companies of Berlin.
package inberlinwohnen

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"

	"apartbot/internal/domain"
)

const (
	// Name is the source key and the parser name.
	Name = "inberlinwohnen"

	finderURL      = "https://www.inberlinwohnen.de/wohnungsfinder/"
	userAgent      = "Wohnzilla (+https://github.com/imbpp123/ai-apartbot)"
	requestTimeout = 30 * time.Second
	maxBody        = 10 << 20
	maxPages       = 200
	shortPages     = 3
	perPage        = 10
	pagePause      = time.Second
	fullInterval   = time.Hour
	itemPrefix     = "apartment-"
)

var totalPattern = regexp.MustCompile(`Wir haben ([0-9.]+) Wohnungen`)

// offerPayload is the JSON that the client stores for one flat and that the
// parser reads. Details holds all dt/dd pairs of the flat as plain text.
type offerPayload struct {
	ItemID  string            `json:"itemId"`
	Details map[string]string `json:"details"`
	Link    string            `json:"link"`
}

type finderPage struct {
	total int
	items []offerPayload
}

// Client reads the flat finder page by page. A check reads all pages when it
// is the first one or the last full check is at least one hour old, and only
// the first three pages otherwise. One goroutine calls Fetch.
type Client struct {
	url      string
	http     *http.Client
	now      func() time.Time
	wait     func(context.Context, time.Duration) error
	lastFull time.Time
}

func NewClient() *Client {
	return &Client{url: finderURL, http: &http.Client{Timeout: requestTimeout}, now: time.Now, wait: wait}
}

// Fetch returns the flats of the pages that this check reads, each once.
func (c *Client) Fetch(ctx context.Context) ([]domain.WebOffer, error) {
	start := c.now()
	full := c.lastFull.IsZero() || start.Sub(c.lastFull) >= fullInterval
	var offers []domain.WebOffer
	seen := map[string]bool{}
	pages := 0
	read := 0
	for number := 1; read == 0 || number <= pages; number++ {
		if number > 1 {
			if err := c.wait(ctx, pagePause); err != nil {
				return nil, err
			}
		}

		page, err := c.page(ctx, number)
		if err != nil {
			return nil, err
		}

		read++
		if number == 1 {
			pages = (page.total + perPage - 1) / perPage
			if pages > maxPages {
				return nil, domain.NewSourceError("too_many_pages", fmt.Errorf("%d pages", pages))
			}

			if !full {
				pages = min(pages, shortPages)
			}

			if pages == 0 {
				break
			}
		}

		if len(page.items) == 0 {
			return nil, domain.NewSourceError("short_page", fmt.Errorf("empty page %d of %d", number, pages))
		}

		for _, item := range page.items {
			if seen[item.ItemID] {
				continue
			}

			payload, err := json.Marshal(item)
			if err != nil {
				return nil, err
			}

			seen[item.ItemID] = true
			offers = append(offers, domain.WebOffer{Key: item.ItemID, Payload: payload})
		}
	}

	if full {
		c.lastFull = start
	}

	slog.Info("web source check read", "component", "websource", "source", Name, "mode", mode(full), "pages", read, "offers", len(offers))
	return offers, nil
}

func (c *Client) page(ctx context.Context, number int) (finderPage, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, c.url+"?page="+strconv.Itoa(number), nil)
	if err != nil {
		return finderPage{}, err
	}

	request.Header.Set("User-Agent", userAgent)
	response, err := c.http.Do(request)
	if err != nil {
		return finderPage{}, networkError(ctx, err)
	}
	defer func() { _ = response.Body.Close() }()

	if response.StatusCode < 200 || response.StatusCode > 299 {
		return finderPage{}, domain.NewSourceError("http_"+strconv.Itoa(response.StatusCode), nil)
	}

	data, err := io.ReadAll(io.LimitReader(response.Body, maxBody))
	if err != nil {
		return finderPage{}, networkError(ctx, err)
	}

	return readPage(string(data))
}

// readPage reads the total and the flats of one finder page.
func readPage(text string) (finderPage, error) {
	root, err := html.Parse(strings.NewReader(text))
	if err != nil {
		return finderPage{}, domain.NewSourceError("layout", err)
	}

	page := finderPage{total: -1}
	found := 0
	for node := range root.Descendants() {
		if node.Type == html.TextNode && page.total < 0 {
			if match := totalPattern.FindStringSubmatch(node.Data); match != nil {
				page.total, err = strconv.Atoi(strings.ReplaceAll(match[1], ".", ""))
				if err != nil {
					return finderPage{}, domain.NewSourceError("layout", err)
				}
			}
		}

		id, ok := strings.CutPrefix(attribute(node, "id"), itemPrefix)
		if node.Type != html.ElementNode || node.DataAtom != atom.Div || !ok {
			continue
		}

		found++
		if !isDigits(id) {
			slog.Error("web source offer skipped", "component", "websource", "source", Name, "reason", "missing_id")
			continue
		}

		page.items = append(page.items, readItem(node, id))
	}

	if page.total < 0 {
		return finderPage{}, domain.NewSourceError("layout", errors.New("missing total"))
	}

	if found > 0 && len(page.items) == 0 {
		return finderPage{}, domain.NewSourceError("layout", errors.New("no readable flat"))
	}

	return page, nil
}

func readItem(item *html.Node, id string) offerPayload {
	payload := offerPayload{ItemID: id, Details: map[string]string{}}
	for node := range item.Descendants() {
		if node.Type != html.ElementNode {
			continue
		}

		switch {
		case node.DataAtom == atom.A && attribute(node, "wire:click") == "processDeeplink" && payload.Link == "":
			payload.Link = strings.TrimSpace(attribute(node, "href"))
		case node.DataAtom == atom.Dt:
			label := strings.TrimSuffix(textOf(node), ":")
			value := nextElement(node)
			if label != "" && value != nil && value.DataAtom == atom.Dd {
				payload.Details[strings.TrimSpace(label)] = textOf(value)
			}
		}
	}

	return payload
}

func attribute(node *html.Node, name string) string {
	for _, attr := range node.Attr {
		if attr.Namespace == "" && attr.Key == name {
			return attr.Val
		}
	}

	return ""
}

func nextElement(node *html.Node) *html.Node {
	for next := node.NextSibling; next != nil; next = next.NextSibling {
		if next.Type == html.ElementNode {
			return next
		}
	}

	return nil
}

// textOf returns the text of a node with whitespace collapsed. A line break
// counts as a space.
func textOf(node *html.Node) string {
	var text strings.Builder
	for child := range node.Descendants() {
		switch {
		case child.Type == html.TextNode:
			text.WriteString(child.Data)
		case child.Type == html.ElementNode && child.DataAtom == atom.Br:
			text.WriteString(" ")
		}
	}

	return strings.Join(strings.Fields(text.String()), " ")
}

func isDigits(text string) bool {
	if text == "" {
		return false
	}

	for _, r := range text {
		if r < '0' || r > '9' {
			return false
		}
	}

	return true
}

func mode(full bool) string {
	if full {
		return "full"
	}

	return "short"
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
