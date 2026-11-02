package domain

import (
	"testing"
	"time"
)

func TestSourceMessageFreshness(t *testing.T) {
	now := time.Date(2026, time.November, 2, 12, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		name   string
		sentAt time.Time
		fresh  bool
	}{
		{"now", now, true},
		{"inside window", now.Add(-5*time.Minute + time.Nanosecond), true},
		{"five minute boundary", now.Add(-5 * time.Minute), true},
		{"expired", now.Add(-5*time.Minute - time.Nanosecond), false},
		{"missing date", time.Time{}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := (SourceMessage{SentAt: tc.sentAt}).IsFresh(now); got != tc.fresh {
				t.Fatal("wrong freshness result", got)
			}
		})
	}
}
