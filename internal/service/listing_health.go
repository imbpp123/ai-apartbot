package service

import (
	"log/slog"
	"sync"
	"time"
)

// silenceLimit is how long a Telegram source may give no listing. Web sources
// are not checked, because they can have no new flats for days.
const silenceLimit = 24 * time.Hour

// unreadLimit is the number of messages in a row that the parser cannot read
// before an alert. It means that the source has changed its format.
const unreadLimit = 10

type sourceHealth struct {
	lastListing time.Time
	unread      int
}

// listingHealth alerts when a source gives no usable listings although nothing
// fails. It keeps its state in memory, so a restart starts the time again.
type listingHealth struct {
	mu      sync.Mutex
	sources map[string]*sourceHealth
}

func (h *listingHealth) source(name string, now time.Time) *sourceHealth {
	if h.sources == nil {
		h.sources = make(map[string]*sourceHealth)
	}

	if h.sources[name] == nil {
		h.sources[name] = &sourceHealth{lastListing: now}
	}

	return h.sources[name]
}

// record counts one parse result of the source.
func (h *listingHealth) record(name, status string, now time.Time) {
	h.mu.Lock()
	defer h.mu.Unlock()

	source := h.source(name, now)
	switch status {
	case "parsed":
		source.lastListing, source.unread = now, 0
	case "review":
		source.unread++
		if source.unread == unreadLimit {
			slog.Error("source listings cannot be read", "source", name, "count", source.unread)
		}
	}
}

// checkSilence logs an error for each full silence limit without a listing.
func (h *listingHealth) checkSilence(name string, now time.Time) {
	h.mu.Lock()
	defer h.mu.Unlock()

	source := h.source(name, now)
	if now.Sub(source.lastListing) >= silenceLimit {
		slog.Error("source gave no listings for a day", "source", name)
		source.lastListing = now
	}
}
