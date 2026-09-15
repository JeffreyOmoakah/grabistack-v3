// Package validations owns the evidence pipeline: it turns one idea into a
// budgeted, cached, scored, clustered public report. It depends on
// reddit.Source (tracked), pkg/llm, and the sqlc store — it does not own
// HTTP or vendor I/O.
package validations

import "github.com/JeffreyOmoakah/grabistack-v3/internal/reddit"

// Pipeline steps. These strings are the API contract: they must match the
// PipelineStep union in web/src/lib/types.ts exactly (INV-5).
const (
	StepExpandingQueries     = "expanding_queries"
	StepResolvingCommunities = "resolving_communities"
	StepFetchingEvidence     = "fetching_evidence"
	StepScoring              = "scoring"
	StepGeneratingReport     = "generating_report"
	StepComplete             = "complete"

	StatusPending    = "pending"
	StatusProcessing = "processing"
	StatusCompleted  = "completed"
	StatusFailed     = "failed"
)

// Evidence categories — the PRD §3 table; also mirrors web types.ts.
const (
	CatPain      = "pain"
	CatRequest   = "request"
	CatSpending  = "spending"
	CatAwareness = "awareness"
)

// Demand signals (frontend contract: DemandSignal union).
var demandSignals = map[string]bool{"Strong": true, "Moderate": true, "Limited": true, "Niche": true}

// QueriesResult is persisted to validations.queries after stage 1.
type QueriesResult struct {
	Queries            []string `json:"queries"`
	CandidateSubreddit []string `json:"candidate_subreddits"`
}

// ScoredComment is a fetched comment with its LLM relevance verdict.
type ScoredComment struct {
	reddit.Comment
	Relevance int    `json:"relevance"` // 1-5
	Category  string `json:"category"`
}

// EvidenceComment matches web/src/lib/types.ts EvidenceComment exactly:
// { body, author, subreddit, permalink, score }.
type EvidenceComment struct {
	Body      string `json:"body"`
	Author    string `json:"author"`
	Subreddit string `json:"subreddit"`
	Permalink string `json:"permalink"`
	Score     int64  `json:"score"`
}

// EvidenceCluster matches web/src/lib/types.ts EvidenceCluster:
// { category, label, count, comments }.
type EvidenceCluster struct {
	Category string            `json:"category"`
	Label    string            `json:"label"`
	Count    int               `json:"count"`
	Comments []EvidenceComment `json:"comments"`
}

// Summary matches web/src/lib/types.ts PublicReport field-for-field.
type Summary struct {
	ValidationID     string            `json:"validation_id"`
	Idea             string            `json:"idea"`
	DemandSignal     string            `json:"demand_signal"`
	TotalDiscussions int               `json:"total_discussions"`
	EvidenceClusters []EvidenceCluster `json:"evidence_clusters"`
	AISummary        string            `json:"ai_summary"`
	Verdict          string            `json:"verdict"`
	KeyFindings      []string          `json:"key_findings"`
	SpendingEvidence []string          `json:"spending_evidence"`
	PainPoints       []string          `json:"pain_points"`
	CreatedAt        string            `json:"created_at"`
}

// ResultDoc is persisted to validations.result: what the run actually did.
type ResultDoc struct {
	Queries      []string `json:"queries"`
	Subreddits   []string `json:"subreddits"`
	FetchedTotal int      `json:"fetched_total"`
	ScoredTotal  int      `json:"scored_total"`
	KeptTotal    int      `json:"kept_total"`
	Partial      bool     `json:"partial"`
}
