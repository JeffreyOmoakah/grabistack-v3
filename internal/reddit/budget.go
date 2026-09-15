package reddit

import (
	"errors"
	"sync"
)

// ErrBudgetExhausted is returned when a run has consumed its per-tier call
// ceiling. The pipeline finishes with the evidence it has (PRD v3.1 §8:
// never silently overspend).
var ErrBudgetExhausted = errors.New("reddit: call budget exhausted")

// Budget is a hard per-run call ceiling enforced in code (PRD v3.1 §5: it is
// a ceiling, not a target). Cache hits do not consume the budget (INV-1) —
// only TrackedSource bills a live call against it.
//
// It is also the circuit-breaker input: the handler refuses to start a run
// when the account's monthly billed call count already exceeds the ceiling.
type Budget struct {
	mu     sync.Mutex
	spent  map[Endpoint]int
	limits map[Endpoint]int
	total  int
}

// Endpoint identifies a FetchLayer call kind for budget and accounting.
type Endpoint string

const (
	EpSearchComments    Endpoint = "/search-comments"
	EpSearch            Endpoint = "/search"
	EpSearchCommunities Endpoint = "/search-communities"
	EpCommunityDetails  Endpoint = "/community-details"
	EpPost              Endpoint = "/post"
)

// TierBudgets are the per-tier call budgets from the PRD §5 call-budget table.
// Shallow (Free): 8 calls. Deep (Pro/Team): 20 calls.
var TierBudgets = map[string]map[Endpoint]int{
	"shallow": {
		EpSearchCommunities: 1,
		EpSearchComments:    6,
		EpSearch:            1,
		EpCommunityDetails:  0,
		EpPost:              0,
	},
	"deep": {
		EpSearchCommunities: 2,
		EpCommunityDetails:  2,
		EpSearchComments:    10,
		EpSearch:            3,
		EpPost:              3,
	},
}

// NewBudget builds a run budget for a tier ("shallow" or "deep").
func NewBudget(tier string) *Budget {
	limits, ok := TierBudgets[tier]
	if !ok {
		limits = TierBudgets["shallow"]
	}
	clone := make(map[Endpoint]int, len(limits))
	total := 0
	for ep, n := range limits {
		clone[ep] = n
		total += n
	}
	return &Budget{spent: map[Endpoint]int{}, limits: clone, total: total}
}

// Take reserves one call for ep. ErrBudgetExhausted when the endpoint or the
// run ceiling is already consumed.
func (b *Budget) Take(ep Endpoint) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.limits[ep] <= 0 || b.spent[ep] >= b.limits[ep] {
		return ErrBudgetExhausted
	}
	b.spent[ep]++
	return nil
}

// Remaining reports how many calls ep still has (0 when the endpoint is not
// part of this tier's budget).
func (b *Budget) Remaining(ep Endpoint) int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.limits[ep] - b.spent[ep]
}

// TotalLimit is the run's whole-call ceiling (8 shallow, 20 deep).
func (b *Budget) TotalLimit() int { return b.total }
