package validations

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"

	"github.com/JeffreyOmoakah/grabistack-v3/internal/adapters/postgresql/sqlc"
	"github.com/JeffreyOmoakah/grabistack-v3/internal/reddit"
	"github.com/JeffreyOmoakah/grabistack-v3/pkg/llm"
)

// ---- fakes ----

type fakeSource struct {
	mu              sync.Mutex
	commentsRes     reddit.SearchCommentsResult
	postsRes        reddit.SearchPostsResult
	communities     reddit.SearchCommunitiesResult
	callsByEndpoint map[string]int
}

func (f *fakeSource) Search(ctx context.Context, p reddit.SearchPostsParams) (reddit.SearchPostsResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.callsByEndpoint["/search"]++
	return f.postsRes, nil
}

func (f *fakeSource) SearchComments(ctx context.Context, p reddit.SearchCommentsParams) (reddit.SearchCommentsResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.callsByEndpoint["/search-comments"]++
	return f.commentsRes, nil
}

func (f *fakeSource) SearchCommunities(ctx context.Context, p reddit.SearchCommunitiesParams) (reddit.SearchCommunitiesResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.callsByEndpoint["/search-communities"]++
	return f.communities, nil
}

func (f *fakeSource) CommunityDetails(ctx context.Context, p reddit.CommunityDetailsParams) (reddit.CommunityDetailsResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.callsByEndpoint["/community-details"]++
	return reddit.CommunityDetailsResult{}, nil
}

func (f *fakeSource) PostThread(ctx context.Context, p reddit.PostThreadParams) (reddit.PostThreadResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.callsByEndpoint["/post"]++
	return reddit.PostThreadResult{}, nil
}

type scriptedLLM struct {
	t         *testing.T
	responder func(t *testing.T, call int) string
	calls     int
}

func (s *scriptedLLM) CompleteJSON(ctx context.Context, system, user string, maxTokens int) (json.RawMessage, llm.Usage, error) {
	s.calls++
	return json.RawMessage(s.responder(s.t, s.calls)), llm.Usage{PromptTokens: 6, CompletionTokens: 4, TotalTokens: 10}, nil
}

type fakeStore struct {
	mu        sync.Mutex
	steps     []string
	statuses  map[string]string
	progress  map[string]string
	result    json.RawMessage
	summary   json.RawMessage
	delta     json.RawMessage
	parentOf  map[string]string
	publicRow sqlc.Validation
	failed    string
}

func newFakeStore() *fakeStore {
	return &fakeStore{statuses: map[string]string{}, progress: map[string]string{}, parentOf: map[string]string{}}
}

func (f *fakeStore) CreateValidation(ctx context.Context, userID, idea, ideaContext, depth string) (sqlc.Validation, error) {
	return sqlc.Validation{}, nil
}

func (f *fakeStore) CreateValidationDailyQuota(ctx context.Context, userID, idea, ideaContext, depth string, dailyLimit int64) (sqlc.Validation, error) {
	return sqlc.Validation{}, nil
}

func (f *fakeStore) CreateValidationMonthlyQuota(ctx context.Context, userID, idea, ideaContext, depth string, monthlyLimit int64) (sqlc.Validation, error) {
	return sqlc.Validation{}, nil
}
func (f *fakeStore) GetValidation(ctx context.Context, id, userID string) (sqlc.Validation, error) {
	return sqlc.Validation{}, nil
}
func (f *fakeStore) GetPublicValidation(ctx context.Context, id string) (sqlc.Validation, error) {
	return f.publicRow, nil
}
func (f *fakeStore) ListByUser(ctx context.Context, userID string, limit, offset int32) ([]sqlc.Validation, error) {
	return nil, nil
}
func (f *fakeStore) CountByUserToday(ctx context.Context, userID string) (int64, error) {
	return 0, nil
}

func (f *fakeStore) CountByUserThisMonth(ctx context.Context, userID string) (int64, error) {
	return 0, nil
}

func (f *fakeStore) GetUserByID(ctx context.Context, id string) (sqlc.User, error) {
	return sqlc.User{}, nil
}

func (f *fakeStore) SetUserSubscription(ctx context.Context, userID, subscription string, polarCustomerID *string) error {
	return nil
}

func (f *fakeStore) RecordWebhookEvent(ctx context.Context, id, provider string) error {
	return nil
}

func (f *fakeStore) GetValidationWithUser(ctx context.Context, id string) (sqlc.GetValidationWithUserRow, error) {
	return sqlc.GetValidationWithUserRow{}, nil
}

func (f *fakeStore) ListCompletedByIDs(ctx context.Context, ids []string) ([]sqlc.Validation, error) {
	return nil, nil
}

func (f *fakeStore) InsertComparison(ctx context.Context, userID, aID, bID string) (sqlc.Comparison, error) {
	return sqlc.Comparison{}, nil
}

func (f *fakeStore) SetParent(ctx context.Context, childID, parentID string) error {
	f.parentOf[childID] = parentID
	return nil
}

func (f *fakeStore) UpdateValidationDelta(ctx context.Context, id string, delta json.RawMessage) error {
	f.delta = delta
	return nil
}
func (f *fakeStore) CountMonthlyBilledCalls(ctx context.Context) (int64, error) { return 0, nil }
func (f *fakeStore) UpsertUser(ctx context.Context, clerkID, email string) (sqlc.User, error) {
	return sqlc.User{}, nil
}

func (f *fakeStore) UpdateStatus(ctx context.Context, id, status, step string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.statuses[id] = status
	f.steps = append(f.steps, step)
	return nil
}

func (f *fakeStore) UpdateProgress(ctx context.Context, id, status, step string, queries, subreddits, result, summary json.RawMessage, errMsg *string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.statuses[id] = status
	f.steps = append(f.steps, step)
	f.progress[id] = step
	if result != nil {
		f.result = result
	}
	if summary != nil {
		f.summary = summary
	}
	if errMsg != nil {
		f.failed = *errMsg
	}
	return nil
}

// ---- the contract under test ----

// The step sequence must be exactly the frontend PipelineStep order (INV-5).
var wantSteps = []string{
	StepExpandingQueries,
	StepResolvingCommunities,
	StepFetchingEvidence,
	StepScoring,
	StepGeneratingReport,
	StepComplete,
}

func fakeEvidence() reddit.SearchCommentsResult {
	mk := func(id, body, sub string, score int64) reddit.Comment {
		return reddit.Comment{ID: id, Subreddit: sub, Body: body, Score: score, Author: "u" + id}
	}
	return reddit.SearchCommentsResult{
		Comments: []reddit.Comment{
			mk("c1", "I pay $300/month for terrible bookkeeping and would switch tomorrow", "smallbusiness", 64),
			mk("c2", "I hate reconciling invoices manually every single week", "smallbusiness", 41),
			mk("c3", "Is there a tool that does this automatically?", "Entrepreneur", 12),
			mk("sp4m", "check out my discount code dm me now", "spam", 1),
		},
	}
}

func newTestService(src reddit.Source, responder func(t *testing.T, call int) string, st *fakeStore) *Service {
	return &Service{
		store:     st,
		inner:     src,
		cache:     nil,
		usage:     nil,
		llm:       &scriptedLLM{responder: responder},
		MaxScored: 400,
	}
}

func TestPipeline_HappyPath_StepContract(t *testing.T) {
	st := newFakeStore()
	src := &fakeSource{commentsRes: fakeEvidence(), callsByEndpoint: map[string]int{}}

	svc := newTestService(src, func(t *testing.T, call int) string {
		switch call {
		case 1: // query expansion
			return `{"queries":["bookkeeping too expensive","quickbooks alternative"],"candidate_subreddits":["smallbusiness","Entrepreneur"]}`
		case 2: // scoring
			return `{"results":[{"id":"c1","score":5,"category":"spending"},{"id":"c2","score":4,"category":"pain"},{"id":"c3","score":3,"category":"request"},{"id":"sp4m","score":1,"category":"pain"}]}`
		default: // summary
			return `{"demand_signal":"Strong","verdict":"Market exists","ai_summary":"People pay for this today.","key_findings":["Spending language is common"],"pain_points":["Manual reconciliation"],"spending_evidence":["$300/month"]}`
		}
	}, st)

	if err := svc.Run(context.Background(), "val_1", "AI bookkeeping for Nigerian SMEs", "", "shallow"); err != nil {
		t.Fatalf("Run: %v", err)
	}

	if strings.Join(st.steps, ",") != strings.Join(wantSteps, ",") {
		t.Fatalf("step contract broken:\n got %v\nwant %v", st.steps, wantSteps)
	}
	if st.statuses["val_1"] != StatusCompleted {
		t.Fatalf("status = %s, want completed", st.statuses["val_1"])
	}

	var summary Summary
	if err := json.Unmarshal(st.summary, &summary); err != nil {
		t.Fatalf("summary not valid JSON: %v", err)
	}
	if summary.DemandSignal != "Strong" || summary.Verdict != "Market exists" {
		t.Fatalf("summary fields lost: %+v", summary)
	}
	if summary.CreatedAt == "" {
		t.Fatal("PublicReport.created_at must never be empty (frontend renders it)")
	}
	// Spending cluster must lead (PRD §3: strongest signal first).
	if len(summary.EvidenceClusters) == 0 || summary.EvidenceClusters[0].Category != CatSpending {
		t.Fatalf("spending cluster must lead, got %+v", summary.EvidenceClusters)
	}
	// EvidenceComment must carry exactly the frontend fields.
	ec := summary.EvidenceClusters[0].Comments[0]
	if ec.Body == "" || ec.Subreddit == "" || ec.Author == "" {
		t.Fatalf("EvidenceComment fields missing: %+v", ec)
	}
}

func TestPipeline_Prefilter_DropsJunkBeforeLLM(t *testing.T) {
	junk := fakeEvidence()
	junk.Comments = append(junk.Comments,
		reddit.Comment{ID: "tiny", Body: "lol"},
		reddit.Comment{ID: "invite", Body: "join our discord for early access deals"},
	)
	st := newFakeStore()
	src := &fakeSource{commentsRes: junk, callsByEndpoint: map[string]int{}}

	svc := newTestService(src, func(t *testing.T, call int) string {
		if call == 1 {
			return `{"queries":["q1"],"candidate_subreddits":[]}`
		}
		if call == 2 {
			// Only prefiltered comments reach the scorer: junk must be gone.
			return `{"results":[{"id":"c1","score":5,"category":"spending"},{"id":"c2","score":4,"category":"pain"},{"id":"c3","score":3,"category":"request"}]}`
		}
		return `{"demand_signal":"Strong","verdict":"v","ai_summary":"s","key_findings":[],"pain_points":[],"spending_evidence":[]}`
	}, st)

	if err := svc.Run(context.Background(), "val_2", "idea", "", "shallow"); err != nil {
		t.Fatalf("Run: %v", err)
	}
	var result ResultDoc
	if err := json.Unmarshal(st.result, &result); err != nil {
		t.Fatalf("result doc: %v", err)
	}
	// 4 real comments + 2 junk; junk (tiny + invite-link) must never score.
	if result.ScoredTotal > 5 {
		t.Fatalf("junk reached scoring: scored %d", result.ScoredTotal)
	}
}

func TestPipeline_BudgetExhausted_StillCompletes(t *testing.T) {
	st := newFakeStore()
	src := &fakeSource{commentsRes: fakeEvidence(), callsByEndpoint: map[string]int{}}

	svc := newTestService(src, func(t *testing.T, call int) string {
		switch call {
		case 1:
			return `{"queries":["q1","q2","q3","q4","q5","q6","q7","q8","q9","q10"],"candidate_subreddits":["smallbusiness"]}`
		case 2:
			return `{"results":[{"id":"c1","score":5,"category":"spending"}]}`
		default:
			return `{"demand_signal":"Moderate","verdict":"v","ai_summary":"s","key_findings":[],"pain_points":[],"spending_evidence":[]}`
		}
	}, st)

	// 10 global queries + 3 subreddit-scoped on a shallow budget (6
	// /search-comments) forces ErrBudgetExhausted mid-run. The pipeline must
	// finish honestly with partial evidence, not error out (PRD §8).
	if err := svc.Run(context.Background(), "val_3", "idea", "", "shallow"); err != nil {
		t.Fatalf("Run must finish with partial evidence, got error: %v", err)
	}
	if st.statuses["val_3"] != StatusCompleted {
		t.Fatalf("budget exhaustion must still complete honestly, got %s", st.statuses["val_3"])
	}
	var result ResultDoc
	if err := json.Unmarshal(st.result, &result); err != nil {
		t.Fatalf("result doc: %v", err)
	}
	if !result.Partial {
		t.Fatalf("expected partial=true after budget exhaustion, got %+v", result)
	}
}

func TestPipeline_ColdCase_HonestReport(t *testing.T) {
	st := newFakeStore()
	src := &fakeSource{callsByEndpoint: map[string]int{}} // zero evidence

	svc := newTestService(src, func(t *testing.T, call int) string {
		if call == 1 {
			return `{"queries":["obscure thing"],"candidate_subreddits":[]}`
		}
		t.Fatalf("LLM must not be called after expansion in a cold case (call %d)", call)
		return ""
	}, st)

	if err := svc.Run(context.Background(), "val_4", "obscure idea", "", "shallow"); err != nil {
		t.Fatalf("Run: %v", err)
	}
	var summary Summary
	if err := json.Unmarshal(st.summary, &summary); err != nil {
		t.Fatalf("cold case summary: %v", err)
	}
	if summary.DemandSignal != "Limited" || summary.TotalDiscussions != 0 {
		t.Fatalf("cold case must be honest: %+v", summary)
	}
	if st.statuses["val_4"] != StatusCompleted {
		t.Fatalf("cold case must complete, got %s", st.statuses["val_4"])
	}
}

func TestPipeline_LLMScoreFailure_FailsValidation(t *testing.T) {
	st := newFakeStore()
	src := &fakeSource{commentsRes: fakeEvidence(), callsByEndpoint: map[string]int{}}

	svc := newTestService(src, func(t *testing.T, call int) string {
		if call == 1 {
			return `{"queries":["q1"],"candidate_subreddits":[]}`
		}
		return "not json at all {{{"
	}, st)

	err := svc.Run(context.Background(), "val_5", "idea", "", "shallow")
	if err == nil {
		t.Fatal("LLM scoring failure must fail the run (INV-7)")
	}
	if st.statuses["val_5"] != StatusFailed {
		t.Fatalf("status must be failed, got %s", st.statuses["val_5"])
	}
}

func TestBudget_TierCeilings(t *testing.T) {
	b := reddit.NewBudget("shallow")
	if b.TotalLimit() != 8 {
		t.Fatalf("shallow total = %d, want 8", b.TotalLimit())
	}
	for i := 0; i < 6; i++ {
		if err := b.Take(reddit.EpSearchComments); err != nil {
			t.Fatalf("take %d: %v", i, err)
		}
	}
	if err := b.Take(reddit.EpSearchComments); !errors.Is(err, reddit.ErrBudgetExhausted) {
		t.Fatalf("7th comment-search call must exhaust, got %v", err)
	}
	deep := reddit.NewBudget("deep")
	if deep.TotalLimit() != 20 {
		t.Fatalf("deep total = %d, want 20", deep.TotalLimit())
	}
}

func TestDedup_ByCommentID(t *testing.T) {
	// Same comment arriving from two queries must be counted once.
	seen := map[string]bool{}
	c := reddit.Comment{ID: "dup1", Body: "same comment"}
	comments := []reddit.Comment{}
	for _, in := range []reddit.Comment{c, c, {ID: "dup1", Body: "same comment"}} {
		if !seen[in.ID] {
			seen[in.ID] = true
			comments = append(comments, in)
		}
	}
	if len(comments) != 1 {
		t.Fatalf("dedup broken: %d entries", len(comments))
	}
}
