// Package gewobag reads the flats of the search on gewobag.de.
package gewobag

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"path"
	"slices"
	"strconv"
	"strings"
	"time"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"

	"apartbot/internal/domain"
)

const (
	// Name is the source key and the parser name.
	Name = "gewobag"

	searchURL      = "https://www.gewobag.de/fuer-mietinteressentinnen/suche/wohnung/"
	newestFirst    = "?sort-by=recent"
	userAgent      = "Wohnzilla (+https://github.com/imbpp123/ai-apartbot)"
	requestTimeout = 30 * time.Second
	maxBody        = 10 << 20
	maxPages       = 50
	pagePause      = time.Second
	fullInterval   = time.Hour
)

// offerPayload is the JSON that the client stores for one flat and that the
// parser reads. The texts are kept as the page shows them.
type offerPayload struct {
	ID       string `json:"id"`
	Link     string `json:"link"`
	Locality string `json:"locality"`
	Address  string `json:"address"`
	Size     string `json:"size"`
	Rent     string `json:"rent"`
}

type resultPage struct {
	pages int
	items []offerPayload
}

// Client reads the search page by page, newest flats first. A check reads all
// pages when it is the first one or the last full check is at least one hour
// old, and only the first page otherwise. One goroutine calls Fetch.
type Client struct {
	url      string
	http     *http.Client
	now      func() time.Time
	wait     func(context.Context, time.Duration) error
	lastFull time.Time
}

func NewClient() *Client {
	return &Client{url: searchURL, http: &http.Client{Timeout: requestTimeout}, now: time.Now, wait: wait}
}

// Fetch returns the flats of the pages that this check reads, each once.
func (c *Client) Fetch(ctx context.Context) ([]domain.WebOffer, error) {
	start := c.now()
	full := c.lastFull.IsZero() || start.Sub(c.lastFull) >= fullInterval

	first, err := c.page(ctx, 1)
	if err != nil {
		return nil, err
	}

	items := first.items
	if full {
		if first.pages > maxPages {
			return nil, domain.NewSourceError("too_many_pages", fmt.Errorf("%d pages", first.pages))
		}

		for number := 2; number <= first.pages; number++ {
			if err := c.wait(ctx, pagePause); err != nil {
				return nil, err
			}

			next, err := c.page(ctx, number)
			if err != nil {
				return nil, err
			}

			items = append(items, next.items...)
		}
	}

	offers, err := webOffers(items)
	if err != nil {
		return nil, err
	}

	if full {
		c.lastFull = start
	}

	return offers, nil
}

func (c *Client) page(ctx context.Context, number int) (resultPage, error) {
	address := c.url
	if number > 1 {
		address += "page/" + strconv.Itoa(number) + "/"
	}

	request, err := http.NewRequestWithContext(ctx, http.MethodGet, address+newestFirst, nil)
	if err != nil {
		return resultPage{}, err
	}

	request.Header.Set("User-Agent", userAgent)
	response, err := c.http.Do(request)
	if err != nil {
		return resultPage{}, domain.NewNetworkError(ctx, err)
	}
	defer func() { _ = response.Body.Close() }()

	if response.StatusCode < 200 || response.StatusCode > 299 {
		return resultPage{}, domain.NewSourceError("http_"+strconv.Itoa(response.StatusCode), nil)
	}

	data, err := io.ReadAll(io.LimitReader(response.Body, maxBody))
	if err != nil {
		return resultPage{}, domain.NewNetworkError(ctx, err)
	}

	return readPage(string(data))
}

// webOffers keeps each flat once. A flat can appear on two pages when the list
// changes while the client reads it.
func webOffers(items []offerPayload) ([]domain.WebOffer, error) {
	var offers []domain.WebOffer
	seen := map[string]bool{}
	for _, item := range items {
		if seen[item.ID] {
			continue
		}

		payload, err := json.Marshal(item)
		if err != nil {
			return nil, err
		}

		seen[item.ID] = true
		offers = append(offers, domain.WebOffer{Key: item.ID, Payload: payload})
	}

	return offers, nil
}

// readPage reads the flats of one page and the number of the last page. The
// site answers 404 after the last page, so a page without a readable flat
// means that its layout changed.
func readPage(text string) (resultPage, error) {
	root, err := html.Parse(strings.NewReader(text))
	if err != nil {
		return resultPage{}, domain.NewSourceError("layout", err)
	}

	page := resultPage{pages: 1}
	for node := range root.Descendants() {
		if hasClass(node, "page-numbers") {
			if number, err := strconv.Atoi(textOf(node)); err == nil {
				page.pages = max(page.pages, number)
			}
		}

		if node.DataAtom != atom.Article || !hasClass(node, "gw-offer") {
			continue
		}

		item := readItem(node)
		if item.ID == "" {
			slog.Error("web source offer skipped", "component", "websource", "source", Name, "reason", "missing_id")
			continue
		}

		page.items = append(page.items, item)
	}

	if len(page.items) == 0 {
		return resultPage{}, domain.NewSourceError("layout", errors.New("no readable flat"))
	}

	return page, nil
}

func readItem(article *html.Node) offerPayload {
	var item offerPayload
	for node := range article.Descendants() {
		switch {
		case node.DataAtom == atom.A && hasClass(node, "read-more-link"):
			item.Link = strings.TrimSpace(attribute(node, "href"))
			item.ID = objectNumber(item.Link)
		case node.DataAtom == atom.Address:
			item.Address = textOf(node)
		case hasClass(node, "angebot-region"):
			item.Locality = cellText(node)
		case hasClass(node, "angebot-area"):
			item.Size = cellText(node)
		case hasClass(node, "angebot-kosten"):
			item.Rent = cellText(node)
		}
	}

	return item
}

// objectNumber returns the last part of ".../mietangebote/<object number>/".
func objectNumber(link string) string {
	parsed, err := url.Parse(link)
	if err != nil {
		return ""
	}

	parent, number := path.Split(strings.TrimRight(parsed.Path, "/"))
	if path.Base(parent) != "mietangebote" {
		return ""
	}

	return number
}

// cellText returns the text of the first td in a table row.
func cellText(row *html.Node) string {
	for node := range row.Descendants() {
		if node.DataAtom == atom.Td {
			return textOf(node)
		}
	}

	return ""
}

func hasClass(node *html.Node, name string) bool {
	return slices.Contains(strings.Fields(attribute(node, "class")), name)
}

func attribute(node *html.Node, name string) string {
	for _, attr := range node.Attr {
		if attr.Namespace == "" && attr.Key == name {
			return attr.Val
		}
	}

	return ""
}

// textOf returns the text of a node with whitespace collapsed.
func textOf(node *html.Node) string {
	var text strings.Builder
	for child := range node.Descendants() {
		if child.Type == html.TextNode {
			text.WriteString(child.Data)
		}
	}

	return strings.Join(strings.Fields(text.String()), " ")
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
