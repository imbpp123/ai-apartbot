// Package howoge reads the Berlin flats of the HOWOGE flat search.
package howoge

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"apartbot/internal/domain"
)

const (
	// Name is the source key and the parser name.
	Name = "howoge"

	searchURL      = "https://www.howoge.de/?type=999&tx_howrealestate_json_list[action]=immoList"
	userAgent      = "Wohnzilla (+https://github.com/imbpp123/ai-apartbot)"
	requestTimeout = 30 * time.Second
	maxBody        = 10 << 20
)

// searchForm is the form that the search page sends without any filter. The
// site ignores the limit and answers with all flats.
var searchForm = url.Values{
	"tx_howrealestate_json_list[page]":  {"1"},
	"tx_howrealestate_json_list[limit]": {"12"},
	"tx_howrealestate_json_list[lang]":  {""},
	"tx_howrealestate_json_list[rooms]": {""},
	"tx_howrealestate_json_list[wbs]":   {""},
}.Encode()

// linkPattern finds the flat number, such as 1770-24035-55.
var linkPattern = regexp.MustCompile(`^/immobiliensuche/wohnungssuche/detail/([0-9]+-[0-9]+-[0-9]+)\.html$`)

// answer counts the flats of building projects in both counters, but does not
// list them in Flats.
type answer struct {
	Count        int                `json:"immocount"`
	ProjectCount int                `json:"teasercount"`
	Flats        *[]json.RawMessage `json:"immoobjects"`
}

type flat struct {
	Title    string  `json:"title"`
	District string  `json:"district"`
	Rent     float64 `json:"rent"`
	Area     float64 `json:"area"`
	Rooms    float64 `json:"rooms"`
	Link     string  `json:"link"`
}

// flatHeader is what the client needs. Only the parser reads the numbers, so
// one flat with a bad value does not stop the check.
type flatHeader struct {
	Title string `json:"title"`
	Link  string `json:"link"`
}

// Client reads all flats of the search in one request.
type Client struct {
	url        string
	http       *http.Client
	incomplete bool
}

func NewClient() *Client {
	return &Client{url: searchURL, http: &http.Client{Timeout: requestTimeout}}
}

// Fetch returns every Berlin flat of the search, each once, with its raw JSON.
func (c *Client) Fetch(ctx context.Context) ([]domain.WebOffer, error) {
	list, err := c.search(ctx)
	if err != nil {
		return nil, err
	}

	c.checkComplete(list)

	var offers []domain.WebOffer
	seen := map[string]bool{}
	for _, raw := range *list.Flats {
		var item flatHeader
		if err := json.Unmarshal(raw, &item); err != nil {
			return nil, domain.NewSourceError("invalid_json", err)
		}

		// HOWOGE also has flats in Brandenburg.
		if _, city, ok := splitTitle(item.Title); ok && city != "Berlin" {
			continue
		}

		key, ok := flatID(item.Link)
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

// checkComplete alerts once when the site starts to list only a part of the flats.
func (c *Client) checkComplete(list answer) {
	incomplete := len(*list.Flats) < list.Count-list.ProjectCount
	if incomplete && !c.incomplete {
		slog.Error("web source list is incomplete", "component", "websource", "source", Name)
	}

	c.incomplete = incomplete
}

func (c *Client) search(ctx context.Context) (answer, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, c.url, strings.NewReader(searchForm))
	if err != nil {
		return answer{}, err
	}

	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	request.Header.Set("User-Agent", userAgent)
	response, err := c.http.Do(request)
	if err != nil {
		return answer{}, domain.NewNetworkError(ctx, err)
	}
	defer func() { _ = response.Body.Close() }()

	if response.StatusCode < 200 || response.StatusCode > 299 {
		return answer{}, domain.NewSourceError("http_"+strconv.Itoa(response.StatusCode), nil)
	}

	body, err := io.ReadAll(io.LimitReader(response.Body, maxBody))
	if err != nil {
		return answer{}, domain.NewNetworkError(ctx, err)
	}

	var list answer
	if err := json.Unmarshal(body, &list); err != nil {
		return answer{}, domain.NewSourceError("invalid_json", err)
	}

	if list.Flats == nil {
		return answer{}, domain.NewSourceError("invalid_json", errors.New("missing flats"))
	}

	return list, nil
}

func flatID(link string) (string, bool) {
	match := linkPattern.FindStringSubmatch(strings.TrimSpace(link))
	if match == nil {
		return "", false
	}

	return match[1], true
}
