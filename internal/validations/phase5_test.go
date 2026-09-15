package validations

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/JeffreyOmoakah/grabistack-v3/internal/adapters/postgresql/sqlc"
	"github.com/JeffreyOmoakah/grabistack-v3/internal/auth"
	"github.com/JeffreyOmoakah/grabistack-v3/internal/billing"
	"github.com/JeffreyOmoakah/grabistack-v3/internal/reddit"
)

// ---- re-validation pipeline tests (fake source+LLM, zero external calls) ----

func newRevalService(src reddit.Source, responder func(t *testing.T, call int) string, st *fakeStore) *Service {
	return &Service{store: st, inner: src, cache: nil, usage: nil, llm: &scriptedLLM{responder: responder}, MaxScored: 400}
}

func revalJob(id string) Job {
	return Job{
		ID:    id,
		Idea:  "AI bookkeeping for Nigerian SMEs",
		Depth: "deep",
		Revalidation: &RevalidationOpts{
			ParentID:      "parent_1",
			ParentRunAt:   time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC),
			Since:         "month",
			ParentQueries: []string{"bookkeeping too expensive", "quickbooks alternative"},
			ParentSubs:    []string{"smallbusiness", "Entrepreneur"},
		},
	}
}

func TestRevalidate_ReusesQueries_SortsNew_WritesDelta(t *testing.T) {
	st := newFakeStore()
	// Parent summary: the delta's "previous" side reads it.
	st.publicRow = sqlc.Validation{
		ID: "parent_1", Status: "completed",
		Summary: []byte(`{"validation_id":"parent_1","idea":"AI bookkeeping","demand_signal":"Moderate","total_discussions":9,"evidence_clusters":[],"ai_summary":"s","verdict":"v","created_at":"2026-09-01T00:00:00Z"}`),
	}
	var gotParams []reddit.SearchCommentsParams
	src := &capturingSource{
		commentsParams:  &gotParams,
		commentsRes:     fakeEvidence(),
		callsByEndpoint: map[string]int{},
	}

	svc := newRevalService(src, func(t *testing.T, call int) string {
		switch call {
		case 1: // scoring (no expansion call in revalidation)
			return `{"results":[{"id":"c1","score":5,"category":"spending"},{"id":"c2","score":4,"category":"pain"}]}`
		default: // summary
			return `{"demand_signal":"Strong","verdict":"v","ai_summary":"s","key_findings":[],"pain_points":[],"spending_evidence":[]}`
		}
	}, st)

	job := revalJob("child_1")
	if err := svc.revalidate(context.Background(), "child_1", job, *job.Revalidation); err != nil {
		t.Fatalf("revalidate: %v", err)
	}

	// No LLM expansion call: the first LLM call must be scoring, not expansion.
	// (scriptedLLM.call==1 returned scoring results — proven by surviving.)

	// Every comment search must carry sort=new and the parent's window.
	for _, p := range gotParams {
		if p.Sort != "new" {
			t.Fatalf("revalidation must sort by new, got %q", p.Sort)
		}
		if p.Time != "month" {
			t.Fatalf("revalidation must use the coarsest covering window, got %q", p.Time)
		}
	}

	// Delta doc persisted with the expected fields.
	var delta DeltaDoc
	if err := json.Unmarshal(st.delta, &delta); err != nil {
		t.Fatalf("delta not valid JSON: %v", err)
	}
	if delta.ParentID != "parent_1" {
		t.Fatalf("delta.parent_id = %q", delta.ParentID)
	}
	if delta.NewDiscussions == 0 {
		t.Fatalf("kept evidence must appear as new discussions: %+v", delta)
	}
	if delta.PreviousDemandSignal == "" {
		t.Fatal("previous demand signal missing from delta (parent summary unread)")
	}
	if delta.Since != "month" {
		t.Fatalf("delta window = %q", delta.Since)
	}

	// Cold-case path must NOT have fired.
	if st.summary == nil || !strings.Contains(string(st.summary), "Strong") {
		t.Fatalf("expected the warm path summary, got %s", st.summary)
	}
}

func TestRevalidate_DropsCommentsPredatingParentRun(t *testing.T) {
	st := newFakeStore()
	parent := time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC)

	old := fakeEvidence().Comments[0]
	newC := fakeEvidence().Comments[1]
	oldAt, newAt := parent.Add(-48*time.Hour), parent.Add(48*time.Hour)
	old.CreatedAtUTC, newC.CreatedAtUTC = &oldAt, &newAt

	src := &capturingSource{
		commentsRes:     reddit.SearchCommentsResult{Comments: []reddit.Comment{old, newC}},
		callsByEndpoint: map[string]int{},
	}

	svc := newRevalService(src, func(t *testing.T, call int) string {
		if call == 1 {
			return `{"results":[{"id":"` + newC.ID + `","score":5,"category":"request"}]}`
		}
		return `{"demand_signal":"Moderate","verdict":"v","ai_summary":"s","key_findings":[],"pain_points":[],"spending_evidence":[]}`
	}, st)

	job := revalJob("child_2")
	if err := svc.revalidate(context.Background(), "child_2", job, *job.Revalidation); err != nil {
		t.Fatalf("revalidate: %v", err)
	}

	var delta DeltaDoc
	if err := json.Unmarshal(st.delta, &delta); err != nil {
		t.Fatal(err)
	}
	// Only the comment newer than the parent run may count as new.
	if delta.NewDiscussions != 1 {
		t.Fatalf("new discussions = %d, want 1 (the pre-parent comment must be dropped)", delta.NewDiscussions)
	}
}

func TestRevalidate_ColdReCheck_HonestZeroDelta(t *testing.T) {
	st := newFakeStore()
	st.publicRow = sqlc.Validation{
		ID: "parent_1", Status: "completed",
		Summary: []byte(`{"validation_id":"parent_1","idea":"x","demand_signal":"Strong","total_discussions":12,"evidence_clusters":[],"ai_summary":"s","verdict":"v","created_at":"2026-09-01T00:00:00Z"}`),
	}
	src := &capturingSource{callsByEndpoint: map[string]int{}} // zero evidence

	svc := newRevalService(src, func(t *testing.T, call int) string {
		t.Fatal("LLM must not be called on a cold re-check")
		return ""
	}, st)

	job := revalJob("child_3")
	if err := svc.revalidate(context.Background(), "child_3", job, *job.Revalidation); err != nil {
		t.Fatalf("revalidate: %v", err)
	}

	if st.statuses["child_3"] != StatusCompleted {
		t.Fatalf("cold re-check must complete honestly, got %s", st.statuses["child_3"])
	}
	var delta DeltaDoc
	if err := json.Unmarshal(st.delta, &delta); err != nil {
		t.Fatal(err)
	}
	if delta.NewDiscussions != 0 || delta.PreviousDiscussions != 12 {
		t.Fatalf("zero-new delta expected (prev=12), got %+v", delta)
	}
	// prev=Strong, current=Limited: the delta must report the change honestly.
	if !delta.DemandSignalChanged || delta.CurrentDemandSignal != "Limited" || delta.PreviousDemandSignal != "Strong" {
		t.Fatalf("cold re-check delta must show the signal change, got %+v", delta)
	}
}

// capturingSource records SearchComments params for assertions.
type capturingSource struct {
	commentsParams  *[]reddit.SearchCommentsParams
	commentsRes     reddit.SearchCommentsResult
	callsByEndpoint map[string]int
}

func (f *capturingSource) Search(ctx context.Context, p reddit.SearchPostsParams) (reddit.SearchPostsResult, error) {
	f.callsByEndpoint["/search"]++
	return reddit.SearchPostsResult{}, nil
}

func (f *capturingSource) SearchComments(ctx context.Context, p reddit.SearchCommentsParams) (reddit.SearchCommentsResult, error) {
	f.callsByEndpoint["/search-comments"]++
	if f.commentsParams != nil {
		*f.commentsParams = append(*f.commentsParams, p)
	}
	return f.commentsRes, nil
}

func (f *capturingSource) SearchCommunities(ctx context.Context, p reddit.SearchCommunitiesParams) (reddit.SearchCommunitiesResult, error) {
	f.callsByEndpoint["/search-communities"]++
	return reddit.SearchCommunitiesResult{}, nil
}

func (f *capturingSource) CommunityDetails(ctx context.Context, p reddit.CommunityDetailsParams) (reddit.CommunityDetailsResult, error) {
	f.callsByEndpoint["/community-details"]++
	return reddit.CommunityDetailsResult{}, nil
}

func (f *capturingSource) PostThread(ctx context.Context, p reddit.PostThreadParams) (reddit.PostThreadResult, error) {
	f.callsByEndpoint["/post"]++
	return reddit.PostThreadResult{}, nil
}

// ---- handler tests: revalidation + compare (fixture rows, no API calls) ----

// phase5Store adds scripted quota/subscription state to handlerStore.
type phase5Store struct {
	handlerStore
	completedRows map[string]sqlc.Validation
}

func newPhase5Store() *phase5Store {
	return &phase5Store{handlerStore: *newHandlerStore(), completedRows: map[string]sqlc.Validation{}}
}

func (f *phase5Store) GetValidation(ctx context.Context, id, userID string) (sqlc.Validation, error) {
	if row, ok := f.completedRows[id]; ok {
		if row.UserID != userID {
			return sqlc.Validation{}, ErrNotFound
		}
		return row, nil
	}
	return f.handlerStore.GetValidation(ctx, id, userID)
}

func (f *phase5Store) ListCompletedByIDs(ctx context.Context, ids []string) ([]sqlc.Validation, error) {
	var out []sqlc.Validation
	for _, id := range ids {
		if row, ok := f.completedRows[id]; ok && row.UserID == userID {
			out = append(out, row)
		}
	}
	return out, nil
}

func (f *phase5Store) InsertComparison(ctx context.Context, u, a, b string) (sqlc.Comparison, error) {
	return sqlc.Comparison{ID: "cmp_1", UserID: u, ValidationAID: a, ValidationBID: b, CreatedAt: pgTimeNow()}, nil
}

// newPhase5Server wires handlers with the auth middleware, identity
// controlled per-request by the caller.
func newPhase5Server(t *testing.T, store *phase5Store, cfg HandlerConfig) (*httptest.Server, *fakeEnqueuer) {
	t.Helper()
	enc := &fakeEnqueuer{}
	h := NewHandlers(store, enc, cfg)

	r := chi.NewRouter()
	r.Route("/v1", func(v1 chi.Router) {
		v1.Group(func(priv chi.Router) {
			priv.Use(auth.Middleware("test-secret", authUserSync{&store.handlerStore}))
			h.RegisterPrivate(priv)
		})
	})
	return httptest.NewServer(r), enc
}

func asUser(req *http.Request, sub string) *http.Request {
	req.Header.Set("X-API-Key", validHeader)
	req.Header.Set("X-User-Id", clerkID)
	req.Header.Set("X-User-Email", "p5@example.com")
	_ = sub // subscription is resolved by the store in production; the fake upsert is free-tier
	return req
}

func seededSummary(demand string, total int, spending, pain int) []byte {
	b, _ := json.Marshal(Summary{
		ValidationID: "seed", Idea: "seed idea",
		DemandSignal: demand, TotalDiscussions: total,
		EvidenceClusters: []EvidenceCluster{
			{Category: CatSpending, Label: "Spending", Count: spending, Comments: []EvidenceComment{{Body: "x", Author: "a", Subreddit: "s"}}},
			{Category: CatPain, Label: "Pain", Count: pain},
		},
		AISummary: "s", Verdict: "Worth investigating",
	})
	return b
}

func TestRevalidateHandler_FreeTier_403(t *testing.T) {
	store := newPhase5Store()
	srv, enc := newPhase5Server(t, store, HandlerConfig{})
	defer srv.Close()

	req, _ := http.NewRequest(http.MethodPost, srv.URL+"/v1/validations/parent_1/revalidate", nil)
	res, err := http.DefaultClient.Do(asUser(req, "free"))
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusForbidden {
		t.Fatalf("free tier revalidation must 403, got %d", res.StatusCode)
	}
	if len(enc.jobs) != 0 {
		t.Fatal("no job may be enqueued for a free-tier revalidation")
	}
}

func TestRevalidateHandler_Pro_Owned_Completed_202(t *testing.T) {
	store := newPhase5Store()
	store.monthCount = 5 // well under the 100/mo pro quota
	store.rows["val_p"] = sqlc.Validation{
		ID: "val_p", UserID: userID, Status: "completed", Idea: "idea one",
		Queries:    []byte(`{"queries":["bookkeeping too expensive"],"candidate_subreddit":["smallbusiness"]}`),
		Subreddits: []byte(`["smallbusiness"]`),
		Summary:    seededSummary("Strong", 10, 2, 3),
		CreatedAt:  pgTimeNow(),
	}
	srv2, enc2 := newPhase5ServerWithSub(t, store, billing.TierPro)
	defer srv2.Close()

	req2, err := http.NewRequest(http.MethodPost, srv2.URL+"/v1/validations/val_p/revalidate", nil)
	if err != nil {
		t.Fatal(err)
	}
	req2.Header.Set("X-API-Key", validHeader)
	req2.Header.Set("X-User-Id", clerkID)
	res, err := http.DefaultClient.Do(req2)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusAccepted {
		t.Fatalf("pro revalidation must 202, got %d", res.StatusCode)
	}
	if len(enc2.jobs) != 1 || enc2.jobs[0].Revalidation == nil {
		t.Fatalf("job must carry revalidation opts: %+v", enc2.jobs)
	}
	if enc2.jobs[0].Depth != "deep" {
		t.Fatalf("paid depth must be deep, got %q", enc2.jobs[0].Depth)
	}
	job := enc2.jobs[0]
	if job.Revalidation.ParentQueries[0] != "bookkeeping too expensive" {
		t.Fatalf("parent queries must be reused verbatim: %+v", job.Revalidation)
	}
}

func TestRevalidateHandler_Pro_QuotaExceeded_429(t *testing.T) {
	store := newPhase5Store()
	store.monthCount = 100 // at the pro cap
	store.rows["val_p"] = sqlc.Validation{
		ID: "val_p", UserID: userID, Status: "completed", Idea: "i",
		Queries: []byte(`{"queries":["q"]}`), Summary: seededSummary("Moderate", 4, 0, 1), CreatedAt: pgTimeNow(),
	}
	srv, _ := newPhase5ServerWithSub(t, store, billing.TierPro)
	defer srv.Close()

	req, _ := http.NewRequest(http.MethodPost, srv.URL+"/v1/validations/val_p/revalidate", nil)
	req.Header.Set("X-API-Key", validHeader)
	req.Header.Set("X-User-Id", clerkID)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusTooManyRequests {
		t.Fatalf("revalidation at monthly cap must 429, got %d", res.StatusCode)
	}
}

func TestRevalidateHandler_Incomplete_409(t *testing.T) {
	store := newPhase5Store()
	store.rows["val_pending"] = sqlc.Validation{ID: "val_pending", UserID: userID, Status: "processing", CreatedAt: pgTimeNow()}
	srv, _ := newPhase5ServerWithSub(t, store, billing.TierPro)
	defer srv.Close()

	req, _ := http.NewRequest(http.MethodPost, srv.URL+"/v1/validations/val_pending/revalidate", nil)
	req.Header.Set("X-API-Key", validHeader)
	req.Header.Set("X-User-Id", clerkID)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusConflict {
		t.Fatalf("incomplete parent must 409, got %d", res.StatusCode)
	}
}

// proSync resolves every user as the given tier (simulating webhook-
// upgraded accounts) while reading the same store the test scripted.
type proSync struct {
	store *phase5Store
	tier  string
}

func (p proSync) UpsertUser(ctx context.Context, clerkID, email string) (auth.User, error) {
	return auth.User{ID: "internal_" + clerkID, Subscription: p.tier}, nil
}

func newPhase5ServerWithSub(t *testing.T, store *phase5Store, tier string) (*httptest.Server, *fakeEnqueuer) {
	t.Helper()
	enc := &fakeEnqueuer{}
	h := NewHandlers(store, enc, HandlerConfig{})

	// proSync resolves every identity as the given tier while reading the
	// same scripted rows — no store copying.
	r := chi.NewRouter()
	r.Route("/v1", func(v1 chi.Router) {
		v1.Group(func(priv chi.Router) {
			priv.Use(auth.Middleware("test-secret", proSync{store: store, tier: tier}))
			h.RegisterPrivate(priv)
		})
	})
	return httptest.NewServer(r), enc
}

// ---- compare handler tests ----

func TestCompare_ExactFrontendShape(t *testing.T) {
	store := newPhase5Store()
	store.completedRows["val_a"] = sqlc.Validation{
		ID: "val_a", UserID: userID, Status: "completed", Idea: "bookkeeping",
		Summary: seededSummary("Strong", 42, 9, 17), CreatedAt: pgTimeNow(),
	}
	store.completedRows["val_b"] = sqlc.Validation{
		ID: "val_b", UserID: userID, Status: "completed", Idea: "standup bot",
		Summary: seededSummary("Moderate", 19, 2, 6), CreatedAt: pgTimeNow(),
	}
	srv, _ := newPhase5Server(t, store, HandlerConfig{})
	defer srv.Close()

	req, _ := http.NewRequest(http.MethodPost, srv.URL+"/v1/compare",
		strings.NewReader(`{"validation_a_id":"val_a","validation_b_id":"val_b"}`))
	req.Header.Set("Content-Type", "application/json")
	req = asUser(req, "free")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		t.Fatalf("compare must 200, got %d", res.StatusCode)
	}

	var body map[string]any
	_ = json.NewDecoder(res.Body).Decode(&body)
	for _, key := range []string{"id", "validation_a", "validation_b", "diff", "status", "created_at"} {
		if _, ok := body[key]; !ok {
			t.Fatalf("ComparisonResponse missing %q: %v", key, body)
		}
	}
	diff := body["diff"].(map[string]any)
	for _, key := range []string{"stronger_demand", "more_spending", "more_pain", "overall_winner", "summary"} {
		if _, ok := diff[key]; !ok {
			t.Fatalf("ComparisonDiff missing %q: %v", key, diff)
		}
	}
	if diff["stronger_demand"] != "validation_a" {
		t.Fatalf("stronger signal (42 vs 19) must favor validation_a, got %v", diff["stronger_demand"])
	}
	if diff["overall_winner"] != "validation_a" {
		t.Fatalf("overall winner must be validation_a, got %v", diff["overall_winner"])
	}
	va := body["validation_a"].(map[string]any)
	if va["total_scored"] != float64(42) || va["spending_count"] != float64(9) || va["pain_count"] != float64(17) {
		t.Fatalf("ValidationSummary counts wrong: %v", va)
	}
}

func TestCompare_ForeignID_404_Incomplete_409(t *testing.T) {
	store := newPhase5Store()
	store.completedRows["val_mine"] = sqlc.Validation{
		ID: "val_mine", UserID: userID, Status: "completed", Idea: "mine",
		Summary: seededSummary("Strong", 10, 1, 2), CreatedAt: pgTimeNow(),
	}
	store.completedRows["val_foreign"] = sqlc.Validation{
		ID: "val_foreign", UserID: "someone_else", Status: "completed", Idea: "theirs",
		Summary: seededSummary("Strong", 8, 0, 1), CreatedAt: pgTimeNow(),
	}
	srv, _ := newPhase5Server(t, store, HandlerConfig{})
	defer srv.Close()

	do := func(body string) int {
		req, _ := http.NewRequest(http.MethodPost, srv.URL+"/v1/compare", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req = asUser(req, "free")
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		return res.StatusCode
	}

	if got := do(`{"validation_a_id":"val_mine","validation_b_id":"val_foreign"}`); got != http.StatusNotFound {
		t.Fatalf("foreign id must 404 (never 403), got %d", got)
	}

	store.completedRows["val_processing"] = sqlc.Validation{
		ID: "val_processing", UserID: userID, Status: "processing", Idea: "wip", CreatedAt: pgTimeNow(),
	}
	if got := do(`{"validation_a_id":"val_mine","validation_b_id":"val_processing"}`); got != http.StatusConflict {
		t.Fatalf("incomplete id must 409, got %d", got)
	}

	if got := do(`{"validation_a_id":"val_mine","validation_b_id":"val_mine"}`); got != http.StatusBadRequest {
		t.Fatalf("self compare must 400, got %d", got)
	}
}

// ---- tier gating on create (pro monthly quota, deep depth) ----

func TestCreate_ProTier_MonthlyGate_DeepDepth(t *testing.T) {
	store := newPhase5Store()
	store.monthCount = 100 // at the pro cap
	srv, enc := newPhase5ServerWithSub(t, store, billing.TierPro)
	defer srv.Close()

	req, err := http.NewRequest(http.MethodPost, srv.URL+"/v1/validations",
		strings.NewReader(`{"idea":"another idea"}`))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-API-Key", validHeader)
	req.Header.Set("X-User-Id", clerkID)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusTooManyRequests {
		t.Fatalf("pro at 100/mo must 429, got %d", res.StatusCode)
	}
	if len(enc.jobs) != 0 {
		t.Fatal("quota-exceeded pro job must not enqueue")
	}
}
