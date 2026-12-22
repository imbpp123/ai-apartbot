package service

import (
	"context"
	"log/slog"
	"time"
)

const historyCleanInterval = time.Hour

type HistoryStore interface {
	// DeleteOld deletes messages of all users older than one month.
	DeleteOld(context.Context) error
}

// HistoryCleaner deletes old dialogue messages, also when nobody writes to the bot.
type HistoryCleaner struct {
	store    HistoryStore
	interval time.Duration
}

func NewHistoryCleaner(store HistoryStore) *HistoryCleaner {
	return &HistoryCleaner{store: store, interval: historyCleanInterval}
}

func (c *HistoryCleaner) Run(ctx context.Context) error {
	ticker := time.NewTicker(c.interval)
	defer ticker.Stop()

	for {
		if err := c.store.DeleteOld(ctx); err != nil && ctx.Err() == nil {
			slog.Warn("old dialogue messages were not deleted; will retry")
		}

		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
		}
	}
}
