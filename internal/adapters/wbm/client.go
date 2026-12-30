// Package wbm reads the free flats of the municipal housing company WBM.
package wbm

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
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
	Name = "wbm"

	searchURL      = "https://www.wbm.de/wohnungen-berlin/angebote/"
	userAgent      = "Wohnzilla (+https://github.com/imbpp123/ai-apartbot)"
	requestTimeout = 30 * time.Second
	maxBody        = 10 << 20
	formID         = "openimmo-search-form"
	itemClass      = "openimmo-search-list-item"
	// noOfferClass marks the notice that WBM shows instead of the search
	// form when it has no flat. The spelling is the site's own.
	noOfferClass = "openimmo-no-offer-avilable"
)

var totalPattern = regexp.MustCompile(`^([0-9]+) Mietwohnung`)

// offerPayload is the JSON that the client stores for one flat and that the
// parser reads. Properties maps the labels Warmmiete, Größe and Zimmer to
// their text. Features holds the short marks of the flat, such as "WBS".
type offerPayload struct {
	ID         string            `json:"id"`
	Title      string            `json:"title"`
	Address    string            `json:"address"`
	Properties map[string]string `json:"properties"`
	Features   []string          `json:"features"`
}

type searchPage struct {
	total int
	items []offerPayload
}

// Client reads the search page, which lists the flats in one request. One
// goroutine calls Fetch.
type Client struct {
	url  string
	http *http.Client
	// reportedMore is true after the first report of flats on further pages.
	reportedMore bool
}

func NewClient() *Client {
	return &Client{url: searchURL, http: &http.Client{Timeout: requestTimeout}}
}

// Fetch returns the flats of the search page, each once.
func (c *Client) Fetch(ctx context.Context) ([]domain.WebOffer, error) {
	page, err := c.page(ctx)
	if err != nil {
		return nil, err
	}

	var offers []domain.WebOffer
	seen := map[string]bool{}
	for _, item := range page.items {
		if item.ID == "" {
			slog.Error("web source offer skipped", "component", "websource", "source", Name, "reason", "missing_id")
			continue
		}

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

	// The page form of a longer list is unknown, so report it once.
	if page.total > len(page.items) && !c.reportedMore {
		c.reportedMore = true
		slog.Error("web source offer skipped", "component", "websource", "source", Name, "reason", "more_pages")
	}

	return offers, nil
}

func (c *Client) page(ctx context.Context) (searchPage, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, c.url, nil)
	if err != nil {
		return searchPage{}, err
	}

	request.Header.Set("User-Agent", userAgent)
	response, err := c.http.Do(request)
	if err != nil {
		return searchPage{}, domain.NewNetworkError(ctx, err)
	}
	defer func() { _ = response.Body.Close() }()

	if response.StatusCode < 200 || response.StatusCode > 299 {
		return searchPage{}, domain.NewSourceError("http_"+strconv.Itoa(response.StatusCode), nil)
	}

	data, err := io.ReadAll(io.LimitReader(response.Body, maxBody))
	if err != nil {
		return searchPage{}, domain.NewNetworkError(ctx, err)
	}

	return readPage(string(data))
}

// readPage reads the total and the flats of the search page.
func readPage(text string) (searchPage, error) {
	root, err := html.Parse(strings.NewReader(text))
	if err != nil {
		return searchPage{}, domain.NewSourceError("layout", err)
	}

	var page searchPage
	form, noOffer := false, false
	for node := range root.Descendants() {
		if node.Type != html.ElementNode {
			continue
		}

		switch {
		case attribute(node, "id") == formID:
			form = true
		case hasClass(node, noOfferClass):
			noOffer = true
		case node.DataAtom == atom.H2 && page.total == 0:
			if match := totalPattern.FindStringSubmatch(textOf(node)); match != nil {
				page.total, _ = strconv.Atoi(match[1])
			}
		case hasClass(node, itemClass):
			page.items = append(page.items, readItem(node))
		}
	}

	// Without flats WBM drops the search form and shows only its notice.
	if !form && noOffer && len(page.items) == 0 {
		return searchPage{}, nil
	}

	if !form {
		return searchPage{}, domain.NewSourceError("layout", errors.New("missing search form"))
	}

	if page.total > 0 && len(page.items) == 0 {
		return searchPage{}, domain.NewSourceError("layout", errors.New("no readable flat"))
	}

	return page, nil
}

func readItem(item *html.Node) offerPayload {
	payload := offerPayload{ID: strings.TrimSpace(attribute(item, "data-id")), Properties: map[string]string{}}
	for node := range item.Descendants() {
		if node.Type != html.ElementNode {
			continue
		}

		switch {
		case hasClass(node, "imageTitle"):
			payload.Title = textOf(node)
		case hasClass(node, "address"):
			payload.Address = textOf(node)
		case hasClass(node, "main-property"):
			var value, label string
			for child := range node.Descendants() {
				switch {
				case hasClass(child, "main-property-value"):
					value = textOf(child)
				case hasClass(child, "main-property-label"):
					label = textOf(child)
				}
			}

			payload.Properties[label] = value
		case node.DataAtom == atom.Li && hasClass(node.Parent, "check-property-list"):
			payload.Features = append(payload.Features, textOf(node))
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

func hasClass(node *html.Node, name string) bool {
	for class := range strings.FieldsSeq(attribute(node, "class")) {
		if class == name {
			return true
		}
	}

	return false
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
