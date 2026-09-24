package validations

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/JeffreyOmoakah/grabistack-v3/internal/adapters/postgresql/sqlc"
	"github.com/JeffreyOmoakah/grabistack-v3/internal/auth"
)

// ---- pgtype helpers (build sqlc.Validation rows without pgx plumbing) ----

func pgTimeNow() pgtype.Timestamptz { return pgtype.Timestamptz{Time: time.Now().UTC(), Valid: true} }

func pgText(s string) pgtype.Text { return pgtype.Text{String: s, Valid: true} }

// ---- fakes ----

type fakeEnqueuer struct {
	jobs     []Job
	failNext error // when set, the next Enqueue returns this error
}

func (f *fakeEnqueuer) Enqueue(job Job) error {
	if f.failNext != nil {
		err := f.failNext
		f.failNext = nil
		return err
	}
	f.jobs = append(f.jobs, job)
	return nil
}

// handlerStore returns scripted rows keyed by validation id; ownership is
// enforced exactly like the real store: foreign user -> ErrNotFound.
type handlerStore struct {
	fakeStore
	rows          map[string]sqlc.Validation
	todayCount    int64
	monthCount    int64
	monthlyBilled int64
	nextID        int
}

func newHandlerStore() *handlerStore {
	return &handlerStore{fakeStore: *newFakeStore(), rows: map[string]sqlc.Validation{}}
}

func (f *handlerStore) GetValidation(ctx context.Context, id, userID string) (sqlc.Validation, error) {
	row, ok := f.rows[id]
	if !ok || row.UserID != userID {
		return sqlc.Validation{}, ErrNotFound
	}
	return row, nil
}

func (f *handlerStore) GetPublicValidation(ctx context.Context, id string) (sqlc.Validation, error) {
	row, ok := f.rows[id]
	if !ok {
		return sqlc.Validation{}, ErrNotFound
	}
	return row, nil
}

func (f *handlerStore) CountByUserToday(ctx context.Context, userID string) (int64, error) {
	return f.todayCount, nil
}

func (f *handlerStore) CountMonthlyBilledCalls(ctx context.Context) (int64, error) {
	return f.monthlyBilled, nil
}

// Quota-gated creates model the atomic SQL gate: insert only when the
// count is below the limit (handlerStore's todayCount/monthCount stand in
// for the real COUNT(*) subquery).
func (f *handlerStore) CreateValidationDailyQuota(ctx context.Context, userID, idea, ideaContext, depth string, dailyLimit int64) (sqlc.Validation, error) {
	if f.todayCount >= dailyLimit {
		return sqlc.Validation{}, ErrQuotaExhausted
	}
	return f.CreateValidation(ctx, userID, idea, ideaContext, depth)
}

func (f *handlerStore) CreateValidationMonthlyQuota(ctx context.Context, userID, idea, ideaContext, depth string, monthlyLimit int64) (sqlc.Validation, error) {
	if f.monthCount >= monthlyLimit {
		return sqlc.Validation{}, ErrQuotaExhausted
	}
	return f.CreateValidation(ctx, userID, idea, ideaContext, depth)
}

func (f *handlerStore) CreateValidation(ctx context.Context, userID, idea, ideaContext, depth string) (sqlc.Validation, error) {
	f.nextID++
	id := fmt.Sprintf("val_%d", f.nextID)
	row := sqlc.Validation{ID: id, UserID: userID, Idea: idea, Status: StatusProcessing}
	f.rows[id] = row
	return row, nil
}

func (f *handlerStore) UpsertUser(ctx context.Context, clerkID, email string) (sqlc.User, error) {
	return sqlc.User{ID: "internal_" + clerkID, ClerkID: clerkID, Email: email}, nil
}

func (f *handlerStore) CountByUserThisMonth(ctx context.Context, userID string) (int64, error) {
	return f.monthCount, nil
}
func (f *handlerStore) ListByUser(ctx context.Context, userID string, limit, offset int32) ([]sqlc.Validation, error) {
	rows := make([]sqlc.Validation, 0, len(f.rows))
	for _, row := range f.rows {
		if row.UserID == userID {
			rows = append(rows, row)
		}
	}
	return rows, nil
}

// ---- router assembly (mirrors cmd/server wiring) ----

func newTestServer(store *handlerStore, cfg HandlerConfig) (*httptest.Server, *fakeEnqueuer) {
	enc := &fakeEnqueuer{}
	h := NewHandlers(store, enc, cfg)

	r := chi.NewRouter()
	r.Route("/v1", func(v1 chi.Router) {
		h.RegisterPublic(v1)
		v1.Group(func(priv chi.Router) {
			priv.Use(auth.Middleware("test-secret", authUserSync{store}))
			h.RegisterPrivate(priv)
		})
	})
	return httptest.NewServer(r), enc
}

// authUserSync adapts handlerStore to auth.UserSyncer (mirrors cmd/server).
type authUserSync struct{ store *handlerStore }

func (a authUserSync) UpsertUser(ctx context.Context, clerkID, email string) (auth.User, error) {
	row, err := a.store.UpsertUser(ctx, clerkID, email)
	return auth.User{ID: row.ID, Subscription: row.Subscription}, err
}

const (
	// userID is what the fake UpsertUser resolves for clerkID — rows must
	// carry exactly this to pass the ownership check.
	userID      = "internal_" + clerkID
	clerkID     = "user_clerk_1"
	validHeader = "test-secret"
)

func authed(req *http.Request) *http.Request {
	req.Header.Set("X-API-Key", validHeader)
	req.Header.Set("X-User-Id", clerkID)
	req.Header.Set("X-User-Email", "founder@example.com")
	return req
}

func TestCreate_ResponseMatchesFrontendContract(t *testing.T) {
	store := newHandlerStore()
	srv, enc := newTestServer(store, HandlerConfig{FreeDailyLimit: 1})
	defer srv.Close()

	req, err := http.NewRequest(http.MethodPost, srv.URL+"/v1/validations",
		strings.NewReader(`{"idea":"AI bookkeeping for Nigerian SMEs","context":""}`))
	if err != nil {
		t.Fatal(err)
	}
	req = authed(req)
	req.Header.Set("Content-Type", "application/json")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()

	if res.StatusCode != http.StatusAccepted {
		t.Fatalf("status = %d, want 202", res.StatusCode)
	}
	var body map[string]any
	if err := json.NewDecoder(res.Body).Decode(&body); err != nil {
		t.Fatal(err)
	}
	// Exact frontend CreateResponse keys — extra or misspelled keys break web.
	for _, key := range []string{"id", "status", "report_url", "eta_seconds", "depth"} {
		if _, ok := body[key]; !ok {
			t.Fatalf("CreateResponse missing %q: %v", key, body)
		}
	}
	if len(body) != 5 {
		t.Fatalf("CreateResponse has unexpected extra fields: %v", body)
	}
	if body["depth"] != "shallow" {
		t.Fatalf("free tier must derive shallow depth, got %v", body["depth"])
	}
	if body["report_url"] != "/reports/"+body["id"].(string) {
		t.Fatalf("report_url mismatch: %v", body["report_url"])
	}
	if len(enc.jobs) != 1 || enc.jobs[0].Depth != "shallow" {
		t.Fatalf("job not enqueued correctly: %+v", enc.jobs)
	}
}

func TestCreate_QuotaExceeded_429(t *testing.T) {
	store := newHandlerStore()
	store.todayCount = 1 // free tier: 1/day (PRD v3.1 §4.3)
	srv, enc := newTestServer(store, HandlerConfig{FreeDailyLimit: 1})
	defer srv.Close()

	req, err := http.NewRequest(http.MethodPost, srv.URL+"/v1/validations",
		strings.NewReader(`{"idea":"another idea"}`))
	if err != nil {
		t.Fatal(err)
	}
	req = authed(req)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusTooManyRequests {
		t.Fatalf("status = %d, want 429", res.StatusCode)
	}
	if len(enc.jobs) != 0 {
		t.Fatal("quota-exceeded job must not be enqueued")
	}
}

func TestCreate_CircuitBreaker_503(t *testing.T) {
	store := newHandlerStore()
	store.monthlyBilled = 15000
	srv, _ := newTestServer(store, HandlerConfig{FreeDailyLimit: 1, MonthlyCallCeiling: 15000})
	defer srv.Close()

	req, err := http.NewRequest(http.MethodPost, srv.URL+"/v1/validations",
		strings.NewReader(`{"idea":"another idea"}`))
	if err != nil {
		t.Fatal(err)
	}
	req = authed(req)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want 503", res.StatusCode)
	}
	var body map[string]string
	_ = json.NewDecoder(res.Body).Decode(&body)
	if !strings.Contains(body["error"], "capacity") {
		t.Fatalf("breaker message must be honest about capacity: %q", body["error"])
	}
}

func TestStatus_ForeignID_Is404(t *testing.T) {
	store := newHandlerStore()
	store.rows["val_1"] = sqlc.Validation{ID: "val_1", UserID: "someone_else", Status: "processing", CreatedAt: pgTimeNow()}
	srv, _ := newTestServer(store, HandlerConfig{FreeDailyLimit: 1})
	defer srv.Close()

	req, err := http.NewRequest(http.MethodGet, srv.URL+"/v1/validations/val_1", nil)
	if err != nil {
		t.Fatal(err)
	}
	req = authed(req)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusNotFound {
		t.Fatalf("foreign ID must 404 (never 403), got %d", res.StatusCode)
	}
}

func TestStatus_OwnID_MatchesFrontendShape(t *testing.T) {
	store := newHandlerStore()
	store.rows["val_1"] = sqlc.Validation{
		ID: "val_1", UserID: userID, Status: "processing",
		Step: pgText("fetching_evidence"), CreatedAt: pgTimeNow(),
	}
	srv, _ := newTestServer(store, HandlerConfig{FreeDailyLimit: 1})
	defer srv.Close()

	req, err := http.NewRequest(http.MethodGet, srv.URL+"/v1/validations/val_1", nil)
	if err != nil {
		t.Fatal(err)
	}
	req = authed(req)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()

	var body map[string]any
	_ = json.NewDecoder(res.Body).Decode(&body)
	for _, key := range []string{"id", "status", "step", "created_at"} {
		if _, ok := body[key]; !ok {
			t.Fatalf("StatusResponse missing %q: %v", key, body)
		}
	}
	if body["step"] != "fetching_evidence" {
		t.Fatalf("step must use the types.ts spelling, got %v", body["step"])
	}
}

func TestPublicReport_NoAuthRequired(t *testing.T) {
	store := newHandlerStore()
	store.rows["val_pub"] = sqlc.Validation{
		ID: "val_pub", UserID: userID, Status: "completed",
		Summary:   []byte(`{"validation_id":"val_pub","idea":"x","demand_signal":"Strong","total_discussions":3,"evidence_clusters":[],"ai_summary":"s","verdict":"v","key_findings":[],"spending_evidence":[],"pain_points":[],"created_at":"2026-09-15T00:00:00Z"}`),
		CreatedAt: pgTimeNow(),
	}
	srv, _ := newTestServer(store, HandlerConfig{FreeDailyLimit: 1})
	defer srv.Close()

	// Deliberately no X-API-Key: the report is public (PRD §4.2).
	res, err := http.Get(srv.URL + "/v1/validations/val_pub/report")
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		t.Fatalf("public report must be reachable without auth, got %d", res.StatusCode)
	}
	var body map[string]any
	_ = json.NewDecoder(res.Body).Decode(&body)
	// PublicReport contract keys.
	for _, key := range []string{"validation_id", "idea", "demand_signal", "total_discussions", "evidence_clusters", "ai_summary", "verdict", "created_at"} {
		if _, ok := body[key]; !ok {
			t.Fatalf("PublicReport missing %q: %v", key, body)
		}
	}
}

func TestPublicReport_Incomplete_Is404(t *testing.T) {
	store := newHandlerStore()
	store.rows["val_p"] = sqlc.Validation{ID: "val_p", UserID: userID, Status: "processing", CreatedAt: pgTimeNow()}
	srv, _ := newTestServer(store, HandlerConfig{FreeDailyLimit: 1})
	defer srv.Close()

	res, err := http.Get(srv.URL + "/v1/validations/val_p/report")
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusNotFound {
		t.Fatalf("incomplete report must 404, got %d", res.StatusCode)
	}
}

// Older builds persisted cold-case reports with nil slices, which Go
// marshals as JSON null. The frontend calls .length/.map on these fields,
// so the endpoint must normalize nulls to [] — healing already-stored rows
// without a migration (live regression: /reports 500'd on null arrays).
func TestPublicReport_NullArrays_NormalizedToEmpty(t *testing.T) {
	store := newHandlerStore()
	store.rows["val_null"] = sqlc.Validation{
		ID: "val_null", UserID: userID, Status: "completed",
		Summary:   []byte(`{"validation_id":"val_null","idea":"x","demand_signal":"Limited","total_discussions":0,"evidence_clusters":[],"ai_summary":"No relevant Reddit discussions were found for this idea within the search budget.","verdict":"Limited signal","key_findings":null,"spending_evidence":null,"pain_points":null,"created_at":"2026-09-24T09:05:21Z"}`),
		CreatedAt: pgTimeNow(),
	}
	srv, _ := newTestServer(store, HandlerConfig{FreeDailyLimit: 1})
	defer srv.Close()

	res, err := http.Get(srv.URL + "/v1/validations/val_null/report")
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		t.Fatalf("null-array summary must still serve 200, got %d", res.StatusCode)
	}

	var body map[string]any
	if err := json.NewDecoder(res.Body).Decode(&body); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"key_findings", "spending_evidence", "pain_points"} {
		arr, ok := body[key].([]any)
		if !ok {
			t.Fatalf("%q must be a JSON array (not null/%T), got %v", key, body[key], body[key])
		}
		if len(arr) != 0 {
			t.Fatalf("%q must normalize to empty for a cold-case report, got %v", key, arr)
		}
	}
}

func TestAuth_WrongOrMissingKey_401(t *testing.T) {
	store := newHandlerStore()
	srv, _ := newTestServer(store, HandlerConfig{FreeDailyLimit: 1})
	defer srv.Close()

	res, err := http.Get(srv.URL + "/v1/me")
	if err != nil {
		t.Fatal(err)
	}
	if res.StatusCode != http.StatusUnauthorized {
		t.Fatalf("missing key must 401, got %d", res.StatusCode)
	}

	req, _ := http.NewRequest(http.MethodGet, srv.URL+"/v1/me", nil)
	req.Header.Set("X-API-Key", "wrong-secret")
	req.Header.Set("X-User-Id", clerkID)
	res2, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res2.Body.Close()
	if res2.StatusCode != http.StatusUnauthorized {
		t.Fatalf("wrong key must 401, got %d", res2.StatusCode)
	}
}

func TestMe_ResolvesInternalID(t *testing.T) {
	store := newHandlerStore()
	srv, _ := newTestServer(store, HandlerConfig{FreeDailyLimit: 1})
	defer srv.Close()

	req, err := http.NewRequest(http.MethodGet, srv.URL+"/v1/me", nil)
	if err != nil {
		t.Fatal(err)
	}
	req = authed(req)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()

	var body map[string]any
	_ = json.NewDecoder(res.Body).Decode(&body)
	if body["id"] != "internal_"+clerkID {
		t.Fatalf("me.id must be the internal users.id, got %v", body["id"])
	}
	for _, key := range []string{"id", "email"} {
		if _, ok := body[key]; !ok {
			t.Fatalf("Me missing %q: %v", key, body)
		}
	}
}

func TestDashboard_Shape(t *testing.T) {
	store := newHandlerStore()
	store.rows["v1"] = sqlc.Validation{ID: "v1", UserID: userID, Status: "completed", Idea: "idea one", CreatedAt: pgTimeNow()}
	srv, _ := newTestServer(store, HandlerConfig{FreeDailyLimit: 1})
	defer srv.Close()

	req, err := http.NewRequest(http.MethodGet, srv.URL+"/v1/dashboard/validations?page=1", nil)
	if err != nil {
		t.Fatal(err)
	}
	req = authed(req)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()

	var body map[string]any
	_ = json.NewDecoder(res.Body).Decode(&body)
	for _, key := range []string{"validations", "total", "page", "per_page", "total_pages"} {
		if _, ok := body[key]; !ok {
			t.Fatalf("ListResponse missing %q: %v", key, body)
		}
	}
	items := body["validations"].([]any)
	if len(items) != 1 {
		t.Fatalf("want 1 item, got %d", len(items))
	}
	item := items[0].(map[string]any)
	for _, key := range []string{"id", "idea", "status", "report_url", "created_at"} {
		if _, ok := item[key]; !ok {
			t.Fatalf("ValidationListItem missing %q: %v", key, item)
		}
	}
}
