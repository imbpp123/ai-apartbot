package service

import (
	"context"
	"log/slog"
	"time"
)

const historyCleanInterval = time.Hour

type HistoryStore interface {
	// DeleteOld deletes data of all users older than one month.
	DeleteOld(context.Context) error
}

// HistoryCleaner deletes old dialogue messages and notifications, also when
// nobody writes to the bot.
type HistoryCleaner struct {
	stores   []HistoryStore
	interval time.Duration
}

func NewHistoryCleaner(stores ...HistoryStore) *HistoryCleaner {
	return &HistoryCleaner{stores: stores, interval: historyCleanInterval}
}

func (c *HistoryCleaner) Run(ctx context.Context) error {
	ticker := time.NewTicker(c.interval)
	defer ticker.Stop()

	for {
		for _, store := range c.stores {
			if err := store.DeleteOld(ctx); err != nil && ctx.Err() == nil {
				slog.Warn("old user data was not deleted; will retry")
			}
		}

		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
		}
	}
}
