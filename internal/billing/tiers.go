// Package billing owns subscription tiers and what they allow (PRD §4.3).
// The Polar webhook is the only writer of users.subscription; everything
// here is read-only logic the handlers consume.
package billing

// Tier names stored in users.subscription.
const (
	TierFree = "free"
	TierPro  = "pro"
	TierTeam = "team"
)

// Limits is what one tier allows. Free gates per day; paid tiers gate per
// month (fair use, PRD §4.3 — soft cap surfaced as an honest 429 message).
type Limits struct {
	Depth              string // shallow | deep
	MonthlyValidations int64  // paid tiers; free is gated daily instead
	DailyValidations   int64  // free tier
}

// LimitsFor maps a subscription value to its limits. Unknown values are
// treated as free — a database anomaly must never grant spend.
func LimitsFor(subscription string) Limits {
	switch subscription {
	case TierPro:
		return Limits{Depth: "deep", MonthlyValidations: 100}
	case TierTeam:
		return Limits{Depth: "deep", MonthlyValidations: 400}
	default:
		return Limits{Depth: "shallow", DailyValidations: 1}
	}
}

// IsPaid reports whether the tier gets deep runs and monthly quota.
func IsPaid(subscription string) bool {
	return subscription == TierPro || subscription == TierTeam
}
