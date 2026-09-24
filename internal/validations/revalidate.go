package validations

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/JeffreyOmoakah/grabistack-v3/internal/reddit"
)

// errorsIsBudget reports whether err is the per-run budget exhaustion.
func errorsIsBudget(err error) bool { return errors.Is(err, reddit.ErrBudgetExhausted) }

// RevalidationOpts carries the parent-derived constraints for a
// re-validation run (PRD §4.5).
type RevalidationOpts struct {
	ParentID      string
	ParentRunAt   time.Time // parent.created_at: the local window boundary
	Since         string    // coarsest FetchLayer time enum covering the gap
	ParentQueries []string  // reused verbatim; no LLM expansion
	ParentSubs    []string  // resolved subreddits from the parent run
}

// DeltaDoc is the document persisted to validations.delta (PRD §4.5:
// "delta computed at completion time, stored as JSON on child record").
type DeltaDoc struct {
	ParentID             string `json:"parent_id"`
	NewDiscussions       int    `json:"new_discussions"`
	PreviousDiscussions  int    `json:"previous_discussions"`
	TotalDiscussions     int    `json:"total_discussions"`
	NewClusters          int    `json:"new_clusters"`
	PreviousDemandSignal string `json:"previous_demand_signal"`
	CurrentDemandSignal  string `json:"current_demand_signal"`
	DemandSignalChanged  bool   `json:"demand_signal_changed"`
	Since                string `json:"since_window"`
}

// revalidate executes the pipeline for a child row using the parent's
// stored queries and subreddits (skipping expansion and community
// resolution entirely — cheaper and deterministic), injects the
// re-validation window into every evidence fetch, and writes the delta
// document at completion.
func (s *Service) revalidate(ctx context.Context, id string, job Job, opts RevalidationOpts) error {
	if s.nowFunc == nil {
		s.nowFunc = time.Now
	}
	src := reddit.NewTrackedSource(s.inner, s.cache, reddit.NewBudget(job.Depth), s.usage)

	if err := s.store.UpdateStatus(ctx, id, StatusProcessing, StepResolvingCommunities); err != nil {
		return fmt.Errorf("pipeline: mark processing: %w", err)
	}

	queriesJSON, _ := json.Marshal(QueriesResult{Queries: opts.ParentQueries, CandidateSubreddit: opts.ParentSubs})
	if err := s.store.UpdateProgress(ctx, id, StatusProcessing, StepResolvingCommunities, queriesJSON, nil, nil, nil, nil); err != nil {
		return fmt.Errorf("pipeline: save reused queries: %w", err)
	}
	// Note: communities are NOT re-resolved — the parent's stored subreddit
	// names are carried through as scope. One API call saved.

	subsJSON, _ := json.Marshal(opts.ParentSubs)
	if err := s.store.UpdateProgress(ctx, id, StatusProcessing, StepFetchingEvidence, nil, subsJSON, nil, nil, nil); err != nil {
		return fmt.Errorf("pipeline: save subreddits: %w", err)
	}

	communities := make([]reddit.Community, 0, len(opts.ParentSubs))
	for _, name := range opts.ParentSubs {
		communities = append(communities, reddit.Community{Subreddit: name})
	}

	comments, posts, partialFetch := s.fetchEvidenceRevalidation(ctx, src, id, opts, communities, job.Depth)
	if len(comments) == 0 && len(posts) == 0 {
		// Cold re-check: complete honestly with a zero delta.
		return s.finishRevalidation(ctx, id, job, opts, nil, partialFetch)
	}

	if err := s.store.UpdateProgress(ctx, id, StatusProcessing, StepScoring, nil, nil, nil, nil, nil); err != nil {
		return fmt.Errorf("pipeline: mark scoring: %w", err)
	}

	scored, prefiltered := prefilter(comments, s.MaxScored)
	scored, err := s.scoreComments(ctx, job.Idea, scored)
	if err != nil {
		return s.fail(ctx, id, fmt.Sprintf("scoring failed: %v", err))
	}
	kept := filterScored(scored, 3)

	if err := s.store.UpdateProgress(ctx, id, StatusProcessing, StepGeneratingReport, nil, nil, nil, nil, nil); err != nil {
		return fmt.Errorf("pipeline: mark report: %w", err)
	}

	return s.finishRevalidation(ctx, id, job, opts, &evidence{
		comments:     comments,
		scored:       scored,
		kept:         kept,
		posts:        posts,
		prefiltered:  prefiltered,
		partialFetch: partialFetch,
	}, partialFetch)
}

// fetchEvidenceRevalidation mirrors fetchEvidence with two differences:
// every search gets Sort=new and the coarsest covering Time enum, and
// results are filtered to CreatedAtUTC strictly after the parent run
// (PRD §4.5 fallback — dedup by comment ID makes this exact).
func (s *Service) fetchEvidenceRevalidation(ctx context.Context, src *reddit.TrackedSource, id string, opts RevalidationOpts, communities []reddit.Community, depth string) ([]reddit.Comment, []reddit.Post, bool) {
	var (
		mu       sync.Mutex
		seen     = map[string]bool{}
		comments []reddit.Comment
		posts    []reddit.Post
		partial  bool
	)

	type job struct{ query, sub string }
	var jobs []job
	for _, q := range opts.ParentQueries {
		jobs = append(jobs, job{query: q})
	}
	switch {
	case depth == "deep" && len(communities) > 0:
		top := communities
		if len(top) > 4 {
			top = top[:4]
		}
		for _, c := range top {
			for _, q := range opts.ParentQueries[:min(3, len(opts.ParentQueries))] {
				jobs = append(jobs, job{query: q, sub: c.Subreddit})
			}
		}
	case depth == "shallow" && len(communities) > 0:
		if len(opts.ParentQueries) > 0 {
			jobs = append(jobs, job{query: opts.ParentQueries[0], sub: communities[0].Subreddit})
		}
	}

	var wg sync.WaitGroup
	sem := make(chan struct{}, 6)
	for _, j := range jobs {
		wg.Add(1)
		go func(j job) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()

			res, err := src.SearchComments(ctx, id, reddit.SearchCommentsParams{
				Query: j.query, Subreddit: j.sub, Sort: "new", Time: opts.Since, Limit: 100, Pages: 3,
			})
			mu.Lock()
			defer mu.Unlock()
			if errorsIsBudget(err) {
				partial = true
				return
			}
			if err != nil || res.Blocked {
				return
			}
			for _, c := range res.Comments {
				if seen[c.ID] {
					continue
				}
				seen[c.ID] = true
				if c.CreatedAtUTC != nil && c.CreatedAtUTC.Before(opts.ParentRunAt) {
					continue // predates the parent run: not "new"
				}
				comments = append(comments, c)
			}
		}(j)
	}
	wg.Wait()

	postLimit := 1
	if depth == "deep" {
		postLimit = 3
	}
	for i := 0; i < postLimit && i < len(opts.ParentQueries); i++ {
		res, err := src.Search(ctx, id, reddit.SearchPostsParams{
			Query: opts.ParentQueries[i], Sort: "new", Time: opts.Since, Limit: 50, Pages: 2,
		})
		if errorsIsBudget(err) {
			partial = true
			break
		}
		if err != nil || res.Blocked {
			continue
		}
		mu.Lock()
		for _, p := range res.Posts {
			key := "post:" + p.ID
			if seen[key] {
				continue
			}
			seen[key] = true
			if p.CreatedAtUTC != nil && p.CreatedAtUTC.Before(opts.ParentRunAt) {
				continue
			}
			posts = append(posts, p)
		}
		mu.Unlock()
	}

	return comments, posts, partial
}

// finishRevalidation persists the child's report and the delta document.
func (s *Service) finishRevalidation(ctx context.Context, id string, job Job, opts RevalidationOpts, ev *evidence, partial bool) error {
	clusters := []EvidenceCluster{}
	keptCount := 0
	newSignal := "Limited"

	if ev != nil {
		clusters = cluster(job.Idea, ev.kept)
		keptCount = len(ev.kept)

		summaryRaw, _, err := s.llm.CompleteJSON(ctx, summarySystem, summaryUser(job.Idea, clusters, len(ev.kept)), 1536)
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
		if demandSignals[narrative.DemandSignal] {
			newSignal = narrative.DemandSignal
		}

		resultDoc := ResultDoc{
			Queries:      opts.ParentQueries,
			Subreddits:   opts.ParentSubs,
			FetchedTotal: len(ev.comments),
			ScoredTotal:  len(ev.scored),
			KeptTotal:    len(ev.kept),
			Partial:      partial,
		}
		summary := Summary{
			ValidationID:     id,
			Idea:             job.Idea,
			CreatedAt:        s.nowFunc().UTC().Format(time.RFC3339),
			DemandSignal:     newSignal,
			TotalDiscussions: keptCount + len(ev.posts),
			EvidenceClusters: clusters,
			AISummary:        narrative.AISummary,
			Verdict:          narrative.Verdict,
			KeyFindings:      nonEmpty(narrative.KeyFindings),
			SpendingEvidence: nonEmpty(narrative.SpendingEvidence),
			PainPoints:       nonEmpty(narrative.PainPoints),
		}
		resultJSON, _ := json.Marshal(resultDoc)
		summaryJSON, _ := json.Marshal(summary)
		if err := s.store.UpdateProgress(ctx, id, StatusCompleted, StepComplete, nil, nil, resultJSON, summaryJSON, nil); err != nil {
			return fmt.Errorf("pipeline: persist revalidation report: %w", err)
		}
	} else {
		// Cold re-check: honest zero-evidence report. Non-nil empty slices
		// so the stored document never carries JSON null arrays (see
		// pipeline.go cold case — null crashed the /reports page).
		summary := Summary{
			ValidationID:     id,
			Idea:             job.Idea,
			CreatedAt:        s.nowFunc().UTC().Format(time.RFC3339),
			DemandSignal:     "Limited",
			TotalDiscussions: 0,
			EvidenceClusters: clusters,
			AISummary:        "No new discussions were found since the previous validation within the search window.",
			Verdict:          "No new signal — the evidence landscape has not changed since the last check.",
			KeyFindings:      []string{},
			SpendingEvidence: []string{},
			PainPoints:       []string{},
		}
		resultJSON, _ := json.Marshal(ResultDoc{Queries: opts.ParentQueries, Subreddits: opts.ParentSubs, Partial: partial})
		summaryJSON, _ := json.Marshal(summary)
		if err := s.store.UpdateProgress(ctx, id, StatusCompleted, StepComplete, nil, nil, resultJSON, summaryJSON, nil); err != nil {
			return fmt.Errorf("pipeline: persist revalidation cold-case: %w", err)
		}
	}

	// Delta document (PRD §4.5), written after the child completes.
	prevCount, prevSignal := parentSummaryStats(ctx, s, opts.ParentID)
	delta := DeltaDoc{
		ParentID:             opts.ParentID,
		NewDiscussions:       totalNew(job, ev),
		PreviousDiscussions:  prevCount,
		TotalDiscussions:     keptCount + postCount(ev),
		NewClusters:          len(clusters),
		PreviousDemandSignal: prevSignal,
		CurrentDemandSignal:  newSignal,
		DemandSignalChanged:  prevSignal != newSignal && prevSignal != "",
		Since:                opts.Since,
	}
	deltaJSON, _ := json.Marshal(delta)
	if err := s.store.UpdateValidationDelta(ctx, id, deltaJSON); err != nil {
		return fmt.Errorf("pipeline: persist delta: %w", err)
	}
	return nil
}

func totalNew(job Job, ev *evidence) int {
	if ev == nil {
		return 0
	}
	return len(ev.kept) + len(ev.posts)
}

func postCount(ev *evidence) int {
	if ev == nil {
		return 0
	}
	return len(ev.posts)
}

// parentSummaryStats reads the parent's stored summary for delta
// comparison; a missing/unparseable parent summary yields zeros so the
// delta still records honestly what the child saw.
func parentSummaryStats(ctx context.Context, s *Service, parentID string) (int, string) {
	row, err := s.store.GetPublicValidation(ctx, parentID)
	if err != nil || len(row.Summary) == 0 {
		return 0, ""
	}
	var sum Summary
	if json.Unmarshal(row.Summary, &sum) != nil {
		return 0, ""
	}
	return sum.TotalDiscussions, sum.DemandSignal
}
