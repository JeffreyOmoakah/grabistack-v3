package validations

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/JeffreyOmoakah/grabistack-v3/internal/reddit"
	"github.com/JeffreyOmoakah/grabistack-v3/pkg/llm"
)

// ErrBudgetGone wraps reddit.ErrBudgetExhausted for the report doc.
var ErrBudgetGone = reddit.ErrBudgetExhausted

// LLM is the pipeline's view of the language model (satisfied by
// *llm.Client; fakes in tests).
type LLM interface {
	CompleteJSON(ctx context.Context, system, user string, maxTokens int) (json.RawMessage, llm.Usage, error)
}

// Service runs the evidence pipeline for one validation. It holds the
// inner Source, the shared cache, and usage recording; the per-run Budget
// is built fresh per job from the run's tier (shallow 8 / deep 20 calls).
type Service struct {
	store     Store
	inner     reddit.Source
	cache     reddit.CacheStore
	usage     reddit.UsageRecorder
	llm       LLM
	MaxScored int              // heuristic prefilter cap (PRD v3.1 §5 step 4; default 400)
	nowFunc   func() time.Time // injectable clock; nil means time.Now
}

// NewService wires the pipeline. cache and usage may be nil (e2e without a DB).
func NewService(store Store, inner reddit.Source, cache reddit.CacheStore, usage reddit.UsageRecorder, client LLM) *Service {
	return &Service{store: store, inner: inner, cache: cache, usage: usage, llm: client, MaxScored: 400}
}

// Run executes all stages for a validation row that already exists in
// pending state. It persists step transitions and never panics upward:
// a fetch-layer failure degrades evidence, an LLM failure fails the run.
func (s *Service) Run(ctx context.Context, id, idea, ideaContext, depth string) error {
	if s.MaxScored <= 0 {
		s.MaxScored = 400
	}
	if s.nowFunc == nil {
		s.nowFunc = time.Now
	}

	// Per-run budget from the tier: cache hits never consume it (INV-1),
	// live calls take tokens, exhaustion degrades to partial evidence.
	src := reddit.NewTrackedSource(s.inner, s.cache, reddit.NewBudget(depth), s.usage)

	if err := s.store.UpdateStatus(ctx, id, StatusProcessing, StepExpandingQueries); err != nil {
		return fmt.Errorf("pipeline: mark processing: %w", err)
	}

	// ---- Stage 1: query expansion (LLM) ----
	queries, candidates, err := s.expandQueries(ctx, idea, ideaContext)
	if err != nil {
		return s.fail(ctx, id, fmt.Sprintf("query expansion failed: %v", err))
	}
	queriesJSON, _ := json.Marshal(QueriesResult{Queries: queries, CandidateSubreddit: candidates})
	if err := s.store.UpdateProgress(ctx, id, StatusProcessing, StepResolvingCommunities, queriesJSON, nil, nil, nil, nil); err != nil {
		return fmt.Errorf("pipeline: save queries: %w", err)
	}

	// ---- Stage 2: community resolution (FetchLayer /search-communities) ----
	communities, partialCommunities, err := s.resolveCommunities(ctx, src, id, candidates, queries)
	if err != nil {
		return s.fail(ctx, id, fmt.Sprintf("community resolution failed: %v", err))
	}
	subNames := make([]string, 0, len(communities))
	for _, c := range communities {
		subNames = append(subNames, c.Subreddit)
	}
	subsJSON, _ := json.Marshal(subNames)
	if err := s.store.UpdateProgress(ctx, id, StatusProcessing, StepFetchingEvidence, nil, subsJSON, nil, nil, nil); err != nil {
		return fmt.Errorf("pipeline: save subreddits: %w", err)
	}

	// ---- Stage 3: evidence fetch (budgeted, cached, concurrent, deduped) ----
	comments, posts, partialFetch := s.fetchEvidence(ctx, src, id, queries, communities, depth)
	if len(comments) == 0 && len(posts) == 0 {
		// Honest cold case: still produce a report (PRD §8 "No results").
		return s.finishWithEvidence(ctx, id, idea, queries, subNames, nil, partialFetch || partialCommunities)
	}

	if err := s.store.UpdateProgress(ctx, id, StatusProcessing, StepScoring, nil, nil, nil, nil, nil); err != nil {
		return fmt.Errorf("pipeline: mark scoring: %w", err)
	}

	// ---- Stage 4: heuristic prefilter + LLM scoring ----
	scored, prefiltered := prefilter(comments, s.MaxScored)
	scored, err = s.scoreComments(ctx, idea, scored)
	if err != nil {
		return s.fail(ctx, id, fmt.Sprintf("scoring failed: %v", err))
	}
	kept := filterScored(scored, 3)

	if err := s.store.UpdateProgress(ctx, id, StatusProcessing, StepGeneratingReport, nil, nil, nil, nil, nil); err != nil {
		return fmt.Errorf("pipeline: mark report: %w", err)
	}

	// ---- Stage 5: clustering + report ----
	return s.finishWithEvidence(ctx, id, idea, queries, subNames, &evidence{
		comments:     comments,
		scored:       scored,
		kept:         kept,
		posts:        posts,
		prefiltered:  prefiltered,
		partialFetch: partialFetch || partialCommunities,
	}, partialFetch || partialCommunities)
}

type evidence struct {
	comments     []reddit.Comment
	scored       []ScoredComment
	kept         []ScoredComment
	posts        []reddit.Post
	prefiltered  int
	partialFetch bool
}

func (s *Service) fail(ctx context.Context, id, msg string) error {
	err := s.store.UpdateProgress(ctx, id, StatusFailed, StepComplete, nil, nil, nil, nil, &msg)
	if err != nil {
		return fmt.Errorf("pipeline: %s (and persisting failure failed: %v)", msg, err)
	}
	return errors.New(msg)
}

// expandQueries runs stage 1.
func (s *Service) expandQueries(ctx context.Context, idea, ideaContext string) ([]string, []string, error) {
	raw, _, err := s.llm.CompleteJSON(ctx, queryExpansionSystem, queryExpansionUser(idea, ideaContext), 1024)
	if err != nil {
		return nil, nil, err
	}
	var parsed QueriesResult
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return nil, nil, fmt.Errorf("expansion JSON: %w", err)
	}
	if len(parsed.Queries) == 0 {
		return nil, nil, errors.New("expansion returned no queries")
	}
	if len(parsed.Queries) > 12 {
		parsed.Queries = parsed.Queries[:12]
	}
	if len(parsed.CandidateSubreddit) > 15 {
		parsed.CandidateSubreddit = parsed.CandidateSubreddit[:15]
	}
	return parsed.Queries, parsed.CandidateSubreddit, nil
}

// resolveCommunities grounds the LLM's subreddit guesses in real ones
// (PRD §3 step 4). Budget exhaustion here is not an error: empty/short
// candidate lists fall back to global comment search.
func (s *Service) resolveCommunities(ctx context.Context, src *reddit.TrackedSource, id string, candidates, queries []string) ([]reddit.Community, bool, error) {
	if len(candidates) == 0 && len(queries) == 0 {
		return nil, false, nil
	}
	probe := strings.Join(candidates, " ")
	if probe == "" {
		probe = strings.Join(queries, " ")
	}
	res, err := src.SearchCommunities(ctx, id, reddit.SearchCommunitiesParams{Query: probe, Limit: 25, Pages: 1})
	if errors.Is(err, reddit.ErrBudgetExhausted) {
		return nil, true, nil
	}
	if err != nil {
		// One failed grounding call must not fail the validation (PRD §8):
		// fall back to global search with the expanded queries.
		return nil, false, nil
	}
	if res.Blocked {
		return nil, true, nil
	}
	return res.Communities, false, nil
}

// fetchEvidence runs the budgeted, concurrent fetch: comment search across
// expanded queries (global + top resolved subreddits), post search for
// thread titles, deep-only /post deep-dives. Dedups by comment ID and
// checks blocked on every response (INV-6).
func (s *Service) fetchEvidence(ctx context.Context, src *reddit.TrackedSource, id string, queries []string, communities []reddit.Community, depth string) ([]reddit.Comment, []reddit.Post, bool) {
	var (
		mu       sync.Mutex
		seen     = map[string]bool{}
		comments []reddit.Comment
		posts    []reddit.Post
		partial  bool
	)

	// Work items: (query, subreddit-or-empty).
	type job struct{ query, sub string }
	var jobs []job
	for _, q := range queries {
		jobs = append(jobs, job{query: q}) // global comment search always runs
	}
	switch {
	case depth == "deep" && len(communities) > 0:
		top := communities
		if len(top) > 4 {
			top = top[:4]
		}
		for _, c := range top {
			for _, q := range queries[:min(3, len(queries))] {
				jobs = append(jobs, job{query: q, sub: c.Subreddit})
			}
		}
	case depth == "shallow" && len(communities) > 0:
		if len(queries) > 0 {
			jobs = append(jobs, job{query: queries[0], sub: communities[0].Subreddit})
		}
	}

	timeFilter := "year"
	limit, pages := 100, 3

	var wg sync.WaitGroup
	sem := make(chan struct{}, 6) // FETCHLAYER_CONCURRENCY from PRD §5 env
	for _, j := range jobs {
		wg.Add(1)
		go func(j job) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()

			res, err := src.SearchComments(ctx, id, reddit.SearchCommentsParams{
				Query: j.query, Subreddit: j.sub, Sort: "relevance", Time: timeFilter, Limit: limit, Pages: pages,
			})
			mu.Lock()
			defer mu.Unlock()
			if errors.Is(err, reddit.ErrBudgetExhausted) {
				partial = true
				return
			}
			if err != nil {
				return // single failed query never fails a validation (PRD §8)
			}
			if res.Blocked {
				partial = true // logged in usage; blocked carries no evidence (INV-6)
				return
			}
			for _, c := range res.Comments {
				if !seen[c.ID] {
					seen[c.ID] = true
					comments = append(comments, c)
				}
			}
		}(j)
	}
	wg.Wait()

	// Post search: titles + comment counts feed the report's discussion count
	// and give the summary stage thread-level context. One call per shallow,
	// up to three per deep, global only (subreddit scoping doubled the cost
	// for marginal gain in the spike).
	postLimit := 1
	if depth == "deep" {
		postLimit = 3
	}
	for i := 0; i < postLimit && i < len(queries); i++ {
		res, err := src.Search(ctx, id, reddit.SearchPostsParams{
			Query: queries[i], Sort: "relevance", Time: timeFilter, Limit: 50, Pages: 2,
		})
		if errors.Is(err, reddit.ErrBudgetExhausted) {
			partial = true
			break
		}
		if err != nil || res.Blocked {
			continue
		}
		mu.Lock()
		for _, p := range res.Posts {
			if !seen["post:"+p.ID] {
				seen["post:"+p.ID] = true
				posts = append(posts, p)
			}
		}
		mu.Unlock()
	}

	return comments, posts, partial
}

// prefilter drops obvious junk before LLM scoring and caps scored volume
// (PRD v3.1 §5 step 4). It prefers high-engagement comments: sort by
// abs(score) desc, then cap.
func prefilter(comments []reddit.Comment, max int) ([]ScoredComment, int) {
	prefiltered := 0
	scored := make([]ScoredComment, 0, len(comments))
	for _, c := range comments {
		trimmed := strings.TrimSpace(c.Body)
		switch {
		case len(trimmed) < 12,
			len(trimmed) > 3000,
			isPromo(trimmed):
			prefiltered++
			continue
		}
		scored = append(scored, ScoredComment{Comment: c})
	}
	// Cap by engagement: keep the loudest first.
	for i := 1; i < len(scored); i++ {
		for j := i; j > 0 && abs64(scored[j].Score) > abs64(scored[j-1].Score); j-- {
			scored[j], scored[j-1] = scored[j-1], scored[j]
		}
	}
	if len(scored) > max {
		prefiltered += len(scored) - max
		scored = scored[:max]
	}
	return scored, prefiltered
}

func isPromo(s string) bool {
	l := strings.ToLower(s)
	for _, marker := range []string{"dm me", "promo code", "discount code", "sign up here", "click here", "http://", "https://discord", "telegram.me", "buysell", "for sale"} {
		if strings.Contains(l, marker) {
			return true
		}
	}
	return false
}

func abs64(n int64) int64 {
	if n < 0 {
		return -n
	}
	return n
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}

// scoreComments batches the prefiltered comments through the LLM (INV-7:
// failure fails the run; it never returns silently-empty).
func (s *Service) scoreComments(ctx context.Context, idea string, comments []ScoredComment) ([]ScoredComment, error) {
	const batchSize = 40
	for start := 0; start < len(comments); start += batchSize {
		end := min(start+batchSize, len(comments))
		batch := comments[start:end]

		raw, _, err := s.llm.CompleteJSON(ctx, scoringSystem, scoringUser(idea, batch), 4096)
		if err != nil {
			return nil, err
		}
		var parsed struct {
			Results []struct {
				ID       string `json:"id"`
				Score    int    `json:"score"`
				Category string `json:"category"`
			} `json:"results"`
		}
		if err := json.Unmarshal(raw, &parsed); err != nil {
			return nil, fmt.Errorf("scoring JSON: %w", err)
		}
		byID := map[string]int{}
		byCat := map[string]string{}
		for _, r := range parsed.Results {
			if r.Score >= 1 && r.Score <= 5 {
				byID[r.ID] = r.Score
				byCat[r.ID] = r.Category
			}
		}
		for i := range batch {
			if sc, ok := byID[batch[i].ID]; ok {
				batch[i].Relevance = sc
				batch[i].Category = normalizeCategory(byCat[batch[i].ID])
			} else {
				batch[i].Relevance = 1 // unjudged = unrelated; filtered below
			}
		}
	}
	return comments, nil
}

func normalizeCategory(c string) string {
	switch strings.ToLower(strings.TrimSpace(c)) {
	case CatPain:
		return CatPain
	case CatRequest:
		return CatRequest
	case CatSpending:
		return CatSpending
	case CatAwareness:
		return CatAwareness
	default:
		return CatPain
	}
}

// filterScored keeps relevance >= min (PRD §5: filter >= 3).
func filterScored(scored []ScoredComment, minRelevance int) []ScoredComment {
	kept := make([]ScoredComment, 0, len(scored))
	for _, c := range scored {
		if c.Relevance >= minRelevance {
			kept = append(kept, c)
		}
	}
	return kept
}

// finishWithEvidence clusters, asks the LLM for the narrative, persists
// result + summary, and marks the run complete.
func (s *Service) finishWithEvidence(ctx context.Context, id, idea string, queries, subreddits []string, ev *evidence, partial bool) error {
	clusters := []EvidenceCluster{}
	totalDiscussions := 0

	if ev != nil {
		clusters = cluster(idea, ev.kept)
		totalDiscussions = len(ev.kept) + len(ev.posts)

		summaryRaw, _, err := s.llm.CompleteJSON(ctx, summarySystem, summaryUser(idea, clusters, len(ev.kept)), 1536)
		if err != nil {
			return s.fail(ctx, id, fmt.Sprintf("summary failed: %v", err))
		}
		var narrative struct {
			DemandSignal     string   `json:"demand_signal"`
			Verdict          string   `json:"verdict"`
			AISummary        string   `json:"ai_summary"`
			KeyFindings      []string `json:"key_findings"`
			PainPoints       []string `json:"pain_points"`
			SpendingEvidence []string `json:"spending_evidence"`
		}
		if err := json.Unmarshal(summaryRaw, &narrative); err != nil {
			return s.fail(ctx, id, fmt.Sprintf("summary JSON: %v", err))
		}
		if !demandSignals[narrative.DemandSignal] {
			narrative.DemandSignal = "Limited"
		}

		resultDoc := ResultDoc{
			Queries:      queries,
			Subreddits:   subreddits,
			FetchedTotal: len(ev.comments),
			ScoredTotal:  len(ev.scored),
			KeptTotal:    len(ev.kept),
			Partial:      partial || ev.prefiltered > len(ev.kept)*3 && len(ev.kept) < 5,
		}
		summary := Summary{
			ValidationID:     id,
			Idea:             idea,
			CreatedAt:        s.nowFunc().UTC().Format(time.RFC3339),
			DemandSignal:     narrative.DemandSignal,
			TotalDiscussions: totalDiscussions,
			EvidenceClusters: clusters,
			AISummary:        narrative.AISummary,
			Verdict:          narrative.Verdict,
			KeyFindings:      nonEmpty(narrative.KeyFindings),
			SpendingEvidence: nonEmpty(narrative.SpendingEvidence),
			PainPoints:       nonEmpty(narrative.PainPoints),
		}

		resultJSON, _ := json.Marshal(resultDoc)
		summaryJSON, _ := json.Marshal(summary)
		completedStep := StepComplete
		if err := s.store.UpdateProgress(ctx, id, StatusCompleted, completedStep, nil, nil, resultJSON, summaryJSON, nil); err != nil {
			return fmt.Errorf("pipeline: persist report: %w", err)
		}
		return nil
	}

	// Cold case: no evidence at all. Honest empty report (PRD §8). The
	// list fields must be non-nil empty slices: nil marshals as JSON null,
	// and the frontend calls .length/.map on them (null crashed /reports).
	summary := Summary{
		ValidationID:     id,
		Idea:             idea,
		CreatedAt:        s.nowFunc().UTC().Format(time.RFC3339),
		DemandSignal:     "Limited",
		TotalDiscussions: 0,
		EvidenceClusters: clusters,
		AISummary:        "No relevant Reddit discussions were found for this idea within the search budget. This usually means the space is very niche, or the idea is phrased in terms the community does not use. Try broadening the idea.",
		Verdict:          "Limited signal — broaden the idea or target a more active problem space",
		KeyFindings:      []string{},
		SpendingEvidence: []string{},
		PainPoints:       []string{},
	}
	resultJSON, _ := json.Marshal(ResultDoc{Queries: queries, Subreddits: subreddits, Partial: partial})
	summaryJSON, _ := json.Marshal(summary)
	if err := s.store.UpdateProgress(ctx, id, StatusCompleted, StepComplete, nil, nil, resultJSON, summaryJSON, nil); err != nil {
		return fmt.Errorf("pipeline: persist cold-case report: %w", err)
	}
	return nil
}

// cluster groups kept comments by category with PRD-style labels.
func cluster(idea string, kept []ScoredComment) []EvidenceCluster {
	byCat := map[string][]ScoredComment{}
	for _, c := range kept {
		byCat[c.Category] = append(byCat[c.Category], c)
	}
	labels := map[string]string{
		CatPain:      "Pain",
		CatRequest:   "Request",
		CatSpending:  "Spending",
		CatAwareness: "Awareness",
	}
	// Deterministic order: spending, pain, request, awareness (PRD: spending
	// is the strongest signal and leads the report).
	out := []EvidenceCluster{}
	for _, cat := range []string{CatSpending, CatPain, CatRequest, CatAwareness} {
		items := byCat[cat]
		if len(items) == 0 {
			continue
		}
		ecs := make([]EvidenceComment, 0, len(items))
		for _, c := range items {
			ecs = append(ecs, EvidenceComment{
				Body:      c.Body,
				Author:    c.Author,
				Subreddit: c.Subreddit,
				Permalink: c.Permalink,
				Score:     c.Score,
			})
		}
		out = append(out, EvidenceCluster{Category: cat, Label: labels[cat], Count: len(items), Comments: ecs})
	}
	return out
}

func nonEmpty(in []string) []string {
	out := make([]string, 0, len(in))
	for _, s := range in {
		if strings.TrimSpace(s) != "" {
			out = append(out, s)
		}
	}
	return out
}
