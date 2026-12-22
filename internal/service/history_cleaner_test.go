package service

import (
	"context"
	"errors"
	"testing"
	"time"
)

type historyStoreStub struct {
	calls  int
	cancel context.CancelFunc
}

func (s *historyStoreStub) DeleteOld(context.Context) error {
	s.calls++
	if s.calls == 3 {
		s.cancel()
	}

	return errors.New("database failed")
}

func TestHistoryCleanerRepeatsAfterErrors(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	store := &historyStoreStub{cancel: cancel}
	other := &historyStoreStub{cancel: func() {}}
	cleaner := NewHistoryCleaner(store, other)
	cleaner.interval = time.Millisecond
	if err := cleaner.Run(ctx); !errors.Is(err, context.Canceled) || store.calls != 3 || other.calls != 3 {
		t.Fatal("cleaner did not repeat or stop", err, store.calls, other.calls)
	}
}
