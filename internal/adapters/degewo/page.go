package degewo

import (
	"errors"
	"log/slog"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"

	"apartbot/internal/domain"
)

const (
	cardClass    = "c-teaser--apartment"
	totalClass   = "results-count"
	nextClass    = "c-pagination__link--next"
	addressClass = "c-definition-list__item--address"
	idAttribute  = "data-openimmo-bookmark-item-uid"
	exposePrefix = "/immosuche/details/"
	inactiveText = "Inserat deaktiviert"
)

var (
	totalPattern   = regexp.MustCompile(`^([0-9.]+) Ergebnis`)
	addressPattern = regexp.MustCompile(`^.+, [0-9]{5} .+$`)
	berlinPattern  = regexp.MustCompile(`^.+, [0-9]{5} Berlin\b`)
)

type listItem struct {
	id      string
	path    string
	details map[string]string
}

type listPage struct {
	items []listItem
	next  string
}

// readList reads the flats and the link to the next page of one search page.
func readList(text string) (listPage, error) {
	root, err := html.Parse(strings.NewReader(text))
	if err != nil {
		return listPage{}, domain.NewSourceError("layout", err)
	}

	var page listPage
	total := -1
	cards := 0
	hasNext := false
	for node := range root.Descendants() {
		switch {
		case hasClass(node, totalClass):
			if match := totalPattern.FindStringSubmatch(textOf(node)); match != nil {
				total, err = strconv.Atoi(strings.ReplaceAll(match[1], ".", ""))
				if err != nil {
					return listPage{}, domain.NewSourceError("layout", err)
				}
			}
		case hasClass(node, nextClass):
			// The last page has this element without a link.
			hasNext = true
			page.next, _, _ = strings.Cut(attribute(node, "href"), "#")
		case hasClass(node, cardClass):
			cards++
			item := readCard(node)
			if item.id == "" || item.path == "" {
				slog.Error("web source offer skipped", "component", "websource", "source", Name, "reason", "missing_id")
				continue
			}

			page.items = append(page.items, item)
		}
	}

	switch {
	case total < 0:
		return listPage{}, domain.NewSourceError("layout", errors.New("missing total"))
	case total > 0 && cards == 0:
		return listPage{}, domain.NewSourceError("short_page", errors.New("page without flats"))
	case cards > 0 && len(page.items) == 0:
		return listPage{}, domain.NewSourceError("layout", errors.New("no readable flat"))
	case !hasNext && total > cards:
		return listPage{}, domain.NewSourceError("layout", errors.New("missing page navigation"))
	case page.next != "" && !strings.HasPrefix(page.next, searchPath+"?"):
		return listPage{}, domain.NewSourceError("layout", errors.New("unknown link to the next page"))
	}

	return page, nil
}

// readCard reads one flat of the list. Its definition lists have the value in
// dt and the label in dd.
func readCard(card *html.Node) listItem {
	item := listItem{details: map[string]string{}}
	for node := range card.Descendants() {
		if node.Type != html.ElementNode {
			continue
		}

		if id := strings.TrimSpace(attribute(node, idAttribute)); id != "" {
			item.id = id
		}

		switch node.DataAtom {
		case atom.A:
			if href := attribute(node, "href"); strings.HasPrefix(href, exposePrefix) {
				item.path = href
			}
		case atom.Dt:
			if label := nextElement(node); label != nil && label.DataAtom == atom.Dd {
				item.details[textOf(label)] = textOf(node)
			}
		}
	}

	return item
}

// readAddress returns the address on the page of the flat with this ID.
func readAddress(text, id string) (string, error) {
	root, err := html.Parse(strings.NewReader(text))
	if err != nil {
		return "", domain.NewSourceError("layout", err)
	}

	address := ""
	sameFlat := false
	for node := range root.Descendants() {
		if node.Type != html.ElementNode {
			continue
		}

		if node.DataAtom == atom.H2 && textOf(node) == inactiveText {
			return "", domain.NewSourceError("inactive_offer", nil)
		}

		if attribute(node, idAttribute) == id {
			sameFlat = true
		}

		if !hasClass(node, addressClass) {
			continue
		}

		for child := range node.Descendants() {
			if child.Type == html.ElementNode && child.DataAtom == atom.Dt {
				address = textOf(child)
			}
		}
	}

	if !sameFlat {
		return "", domain.NewSourceError("wrong_flat", nil)
	}

	if !addressPattern.MatchString(address) {
		return "", domain.NewSourceError("no_address", nil)
	}

	return address, nil
}

func attribute(node *html.Node, name string) string {
	for _, attr := range node.Attr {
		if attr.Namespace == "" && attr.Key == name {
			return attr.Val
		}
	}

	return ""
}

func hasClass(node *html.Node, class string) bool {
	return node.Type == html.ElementNode && slices.Contains(strings.Fields(attribute(node, "class")), class)
}

func nextElement(node *html.Node) *html.Node {
	for next := node.NextSibling; next != nil; next = next.NextSibling {
		if next.Type == html.ElementNode {
			return next
		}
	}

	return nil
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
