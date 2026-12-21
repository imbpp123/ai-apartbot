package domain

// UsageLimits are the daily model turn limits for one user and for all users.
type UsageLimits struct {
	User   int
	Global int
}

// UsageCounters are the stored counters of one user and of all users for one day.
type UsageCounters struct {
	UserTurns   int
	Notified    bool
	GlobalTurns int
	Alerted     bool
}

type UsageOutcome int

const (
	UsageAllowed UsageOutcome = iota
	UsageUserLimit
	UsageGlobalLimit
)

// UsageDecision says if a message may start a model turn. Notify means the
// user gets the limit notice. Alert means the global limit is logged as an
// error.
type UsageDecision struct {
	Outcome UsageOutcome
	Notify  bool
	Alert   bool
}

// DecideUsage decides one message and returns the new counters. The user limit
// wins over the global limit. Each user gets at most one notice per day, and
// the global limit raises at most one alert per day.
func DecideUsage(counters UsageCounters, limits UsageLimits) (UsageDecision, UsageCounters) {
	switch {
	case counters.UserTurns >= limits.User:
		decision := UsageDecision{Outcome: UsageUserLimit, Notify: !counters.Notified}
		counters.Notified = true
		return decision, counters
	case counters.GlobalTurns >= limits.Global:
		decision := UsageDecision{Outcome: UsageGlobalLimit, Notify: !counters.Notified, Alert: !counters.Alerted}
		counters.Notified = true
		counters.Alerted = true
		return decision, counters
	default:
		counters.UserTurns++
		counters.GlobalTurns++
		return UsageDecision{Outcome: UsageAllowed}, counters
	}
}
