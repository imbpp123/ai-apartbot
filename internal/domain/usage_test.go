package domain

import "testing"

func TestDecideUsage(t *testing.T) {
	limits := UsageLimits{User: 2, Global: 5}
	for _, tc := range []struct {
		name     string
		counters UsageCounters
		decision UsageDecision
		next     UsageCounters
	}{
		{"allowed", UsageCounters{UserTurns: 1, GlobalTurns: 4}, UsageDecision{Outcome: UsageAllowed}, UsageCounters{UserTurns: 2, GlobalTurns: 5}},
		{"user limit first message", UsageCounters{UserTurns: 2, GlobalTurns: 3}, UsageDecision{Outcome: UsageUserLimit, Notify: true}, UsageCounters{UserTurns: 2, GlobalTurns: 3, Notified: true}},
		{"user limit later message", UsageCounters{UserTurns: 2, GlobalTurns: 3, Notified: true}, UsageDecision{Outcome: UsageUserLimit}, UsageCounters{UserTurns: 2, GlobalTurns: 3, Notified: true}},
		{"global limit first message", UsageCounters{UserTurns: 0, GlobalTurns: 5}, UsageDecision{Outcome: UsageGlobalLimit, Notify: true, Alert: true}, UsageCounters{GlobalTurns: 5, Notified: true, Alerted: true}},
		{"global limit later message", UsageCounters{UserTurns: 0, GlobalTurns: 5, Notified: true, Alerted: true}, UsageDecision{Outcome: UsageGlobalLimit}, UsageCounters{GlobalTurns: 5, Notified: true, Alerted: true}},
		{"global limit other user after alert", UsageCounters{UserTurns: 1, GlobalTurns: 5, Alerted: true}, UsageDecision{Outcome: UsageGlobalLimit, Notify: true}, UsageCounters{UserTurns: 1, GlobalTurns: 5, Notified: true, Alerted: true}},
		{"both limits give user notice", UsageCounters{UserTurns: 2, GlobalTurns: 5}, UsageDecision{Outcome: UsageUserLimit, Notify: true}, UsageCounters{UserTurns: 2, GlobalTurns: 5, Notified: true}},
		{"lowered limit below stored counter", UsageCounters{UserTurns: 7, GlobalTurns: 9}, UsageDecision{Outcome: UsageUserLimit, Notify: true}, UsageCounters{UserTurns: 7, GlobalTurns: 9, Notified: true}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			decision, next := DecideUsage(tc.counters, limits)
			if decision != tc.decision || next != tc.next {
				t.Fatalf("got %+v %+v, want %+v %+v", decision, next, tc.decision, tc.next)
			}
		})
	}
}
