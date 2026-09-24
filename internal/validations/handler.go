package validations

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/JeffreyOmoakah/grabistack-v3/internal/adapters/postgresql/sqlc"
	"github.com/JeffreyOmoakah/grabistack-v3/internal/auth"
	"github.com/JeffreyOmoakah/grabistack-v3/internal/billing"
	"github.com/JeffreyOmoakah/grabistack-v3/internal/httpx"
)

// HandlerConfig carries the operational knobs the handlers need.
type HandlerConfig struct {
	FreeDailyLimit     int   // 1 (PRD v3.1 §4.3)
	MonthlyCallCeiling int64 // FETCHLAYER_MONTHLY_CALL_CEILING; 0 disables the breaker
}

// Handlers mount on the chi mux under /v1. All responses match
// web/src/lib/types.ts field-for-field (design doc §4).
// Enqueuer schedules a pipeline run (satisfied by *Worker; fakes in tests).
// Returns an error for backpressure (audit H-3): a full queue maps to 429.
type Enqueuer interface {
	Enqueue(job Job) error
}

type Handlers struct {
	store   Store
	worker  Enqueuer
	cfg     HandlerConfig
	nowFunc func() time.Time
}

// NewHandlers wires the API surface.
func NewHandlers(store Store, worker Enqueuer, cfg HandlerConfig) *Handlers {
	return &Handlers{store: store, worker: worker, cfg: cfg, nowFunc: time.Now}
}

// Router is the subset of chi.Router the handlers need (fakes in tests).
type Router interface {
	Post(pattern string, handlerFn http.HandlerFunc)
	Get(pattern string, handlerFn http.HandlerFunc)
}

// RegisterPublic mounts the public report route (no auth — PRD §4.2: the
// only endpoint anyone with the link may call).
func (h *Handlers) RegisterPublic(r Router) {
	r.Get("/validations/{id}/report", h.publicReport)
}

// RegisterPrivate mounts the authenticated routes (auth middleware must be
// active on this mux).
func (h *Handlers) RegisterPrivate(r Router) {
	r.Post("/validations", h.create)
	r.Post("/validations/{id}/revalidate", h.revalidate)
	r.Post("/compare", h.compare)
	r.Get("/validations/{id}", h.status)
	r.Get("/dashboard/validations", h.dashboard)
	r.Get("/me", h.me)
}

// ---- POST /v1/validations/{id}/revalidate ----

// sinceWindow picks the coarsest FetchLayer time enum covering the gap
// since the parent run (PRD §4.5 fallback for enum-only time filters).
func sinceWindow(parent time.Time, now time.Time) string {
	days := now.Sub(parent).Hours() / 24
	switch {
	case days <= 1:
		return "day"
	case days <= 7:
		return "week"
	case days <= 31:
		return "month"
	default:
		return "year"
	}
}

func (h *Handlers) revalidate(w http.ResponseWriter, r *http.Request) {
	user := auth.FromContext(r.Context())
	if user == nil {
		writeErr(w, http.StatusUnauthorized, "unauthenticated")
		return
	}
	id := r.PathValue("id")

	// Re-validation is a paid feature (PRD §4.3: Pro and Team only).
	if !billing.IsPaid(user.Subscription) {
		writeErr(w, http.StatusForbidden, "Re-validation is a Pro feature — upgrade to check an idea for new discussions.")
		return
	}

	// Ownership (INV-10: foreign IDs 404, never 403).
	parent, err := h.store.GetValidation(r.Context(), id, user.ID)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			writeErr(w, http.StatusNotFound, "validation not found")
			return
		}
		writeErr(w, http.StatusInternalServerError, "lookup failed")
		return
	}
	if parent.Status != StatusCompleted || len(parent.Summary) == 0 || string(parent.Summary) == "{}" {
		writeErr(w, http.StatusConflict, "only completed validations can be re-checked")
		return
	}

	// Reused parent artifacts (no new LLM expansion).
	var parentQueries QueriesResult
	_ = json.Unmarshal(parent.Queries, &parentQueries)
	if len(parentQueries.Queries) == 0 {
		writeErr(w, http.StatusConflict, "parent run has no stored queries to reuse")
		return
	}

	// A re-validation consumes one slot of the tier's monthly quota
	// (PRD §4.5: it spends a full fetch budget, so it is not free). The gate
	// is atomic with the INSERT (audit H-2) — a burst of concurrent
	// revalidations cannot exceed the cap.
	limits := billing.LimitsFor(user.Subscription)
	child, err := h.store.CreateValidationMonthlyQuota(r.Context(), user.ID, parent.Idea, parent.Context.String, limits.Depth, int64(limits.MonthlyValidations))
	if err != nil {
		if errors.Is(err, ErrQuotaExhausted) {
			writeErr(w, http.StatusTooManyRequests, "You've hit this month's fair-use limit. It resets on the 1st — see /pricing if you need more.")
			return
		}
		writeErr(w, http.StatusInternalServerError, "could not start re-validation")
		return
	}
	if err := h.store.SetParent(r.Context(), child.ID, parent.ID); err != nil {
		writeErr(w, http.StatusInternalServerError, "could not link re-validation")
		return
	}

	// Circuit breaker still applies to re-validations (they spend credits).
	if h.cfg.MonthlyCallCeiling > 0 {
		billed, err := h.store.CountMonthlyBilledCalls(r.Context())
		if err != nil {
			writeErr(w, http.StatusInternalServerError, "spend check failed")
			return
		}
		if billed >= h.cfg.MonthlyCallCeiling {
			log.Printf("handler: CIRCUIT BREAKER tripped on revalidation (%d >= %d)", billed, h.cfg.MonthlyCallCeiling)
			writeErr(w, http.StatusServiceUnavailable, "Service is at capacity right now. We're on it — try again soon.")
			return
		}
	}

	if h.enqueueOrFail(r.Context(), w, Job{ID: child.ID, Idea: parent.Idea, Depth: limits.Depth, Revalidation: &RevalidationOpts{
		ParentID:      parent.ID,
		ParentRunAt:   parent.CreatedAt.Time,
		Since:         sinceWindow(parent.CreatedAt.Time, h.nowFunc()),
		ParentQueries: parentQueries.Queries,
		ParentSubs:    parentSubreddits(parent.Subreddits),
	}}) {
		return
	}

	writeJSON(w, http.StatusAccepted, createResponse{
		ID:         child.ID,
		Status:     StatusProcessing,
		ReportURL:  "/reports/" + child.ID,
		EtaSeconds: 40,
		Depth:      limits.Depth,
	})
}

// enqueueOrFail schedules a run; on backpressure (ErrQueueFull, audit H-3)
// it marks the row failed so it never sits in processing forever, answers
// 429, and returns true (handled). Other errors answer 500 and return true.
func (h *Handlers) enqueueOrFail(ctx context.Context, w http.ResponseWriter, job Job) bool {
	err := h.worker.Enqueue(job)
	if err == nil {
		return false
	}
	if errors.Is(err, ErrQueueFull) {
		msg := "The queue is full right now — try again in a moment."
		_ = h.store.UpdateProgress(ctx, job.ID, StatusFailed, StepComplete, nil, nil, nil, nil, &msg)
		writeErr(w, http.StatusTooManyRequests, msg)
		return true
	}
	log.Printf("handler: enqueue failed for %s: %v", job.ID, err)
	writeErr(w, http.StatusInternalServerError, "could not queue validation")
	return true
}

// parentSubreddits decodes the stored subreddit list.
func parentSubreddits(raw []byte) []string {
	var subs []string
	_ = json.Unmarshal(raw, &subs)
	return subs
}

// ---- POST /v1/validations ----

type createRequest struct {
	Idea    string `json:"idea"`
	Context string `json:"context"`
}

// createResponse matches web/src/lib/types.ts CreateResponse exactly:
// { id, status, report_url, eta_seconds, depth }.
type createResponse struct {
	ID         string `json:"id"`
	Status     string `json:"status"`
	ReportURL  string `json:"report_url"`
	EtaSeconds int    `json:"eta_seconds"`
	Depth      string `json:"depth"`
}

var ideaRe = regexp.MustCompile(`^[\s\S]{3,280}$`)

func (h *Handlers) create(w http.ResponseWriter, r *http.Request) {
	user := auth.FromContext(r.Context())
	if user == nil {
		writeErr(w, http.StatusUnauthorized, "unauthenticated")
		return
	}

	var req createRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8<<10)).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	req.Idea = strings.TrimSpace(req.Idea)
	req.Context = strings.TrimSpace(req.Context)
	if !ideaRe.MatchString(req.Idea) {
		writeErr(w, http.StatusBadRequest, "idea must be 3-280 characters")
		return
	}
	if len(req.Context) > 2000 {
		writeErr(w, http.StatusBadRequest, "context must be at most 2000 characters")
		return
	}

	// Tier gating (PRD v3.1 §4.3): free = 1/day shallow; pro = 100/mo deep;
	// team = 400/mo deep. Subscription is owned by the Polar webhook.
	limits := billing.LimitsFor(user.Subscription)
	depth := limits.Depth

	// Global spend circuit breaker (PRD v3.1 §7): reject with 503, never
	// queue; in-flight runs finish.
	if h.cfg.MonthlyCallCeiling > 0 {
		billed, err := h.store.CountMonthlyBilledCalls(r.Context())
		if err != nil {
			writeErr(w, http.StatusInternalServerError, "spend check failed")
			return
		}
		if billed >= h.cfg.MonthlyCallCeiling {
			log.Printf("handler: CIRCUIT BREAKER tripped (%d >= %d billed calls this month)", billed, h.cfg.MonthlyCallCeiling)
			writeErr(w, http.StatusServiceUnavailable, "Service is at capacity right now. We're on it — try again soon.")
			return
		}
	}

	// Atomic tier gate (audit H-2): the quota check is part of the INSERT,
	// so concurrent requests cannot all observe a below-cap count and mint
	// rows. At cap the store returns ErrQuotaExhausted and nothing is written.
	var (
		row sqlc.Validation
		err error
	)
	if billing.IsPaid(user.Subscription) {
		row, err = h.store.CreateValidationMonthlyQuota(r.Context(), user.ID, req.Idea, req.Context, depth, int64(limits.MonthlyValidations))
	} else {
		row, err = h.store.CreateValidationDailyQuota(r.Context(), user.ID, req.Idea, req.Context, depth, int64(limits.DailyValidations))
	}
	if err != nil {
		if errors.Is(err, ErrQuotaExhausted) {
			if billing.IsPaid(user.Subscription) {
				writeErr(w, http.StatusTooManyRequests, "You've hit this month's fair-use limit. It resets on the 1st — see /pricing if you need more.")
			} else {
				writeErr(w, http.StatusTooManyRequests, "You've used today's free validation. Upgrade to Pro for 100/month — see /pricing.")
			}
			return
		}
		writeErr(w, http.StatusInternalServerError, "could not start validation")
		return
	}

	if h.enqueueOrFail(r.Context(), w, Job{ID: row.ID, Idea: req.Idea, Context: req.Context, Depth: depth}) {
		return
	}

	writeJSON(w, http.StatusAccepted, createResponse{
		ID:         row.ID,
		Status:     StatusProcessing,
		ReportURL:  "/reports/" + row.ID,
		EtaSeconds: 40, // PRD §5: ~40s ETA
		Depth:      depth,
	})
}

// ---- GET /v1/validations/{id} ----

// statusResponse matches web/src/lib/types.ts ValidationStatusResponse:
// { id, status, step?, error?, result?, summary?, created_at }.
type statusResponse struct {
	ID        string          `json:"id"`
	Status    string          `json:"status"`
	Step      string          `json:"step,omitempty"`
	Error     string          `json:"error,omitempty"`
	Result    json.RawMessage `json:"result,omitempty"`
	Summary   json.RawMessage `json:"summary,omitempty"`
	CreatedAt string          `json:"created_at"`
}

func (h *Handlers) status(w http.ResponseWriter, r *http.Request) {
	user := auth.FromContext(r.Context())
	if user == nil {
		writeErr(w, http.StatusUnauthorized, "unauthenticated")
		return
	}
	id := r.PathValue("id")

	row, err := h.store.GetValidation(r.Context(), id, user.ID) // ownership: foreign ID -> ErrNotFound (INV-4)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			writeErr(w, http.StatusNotFound, "validation not found")
			return
		}
		writeErr(w, http.StatusInternalServerError, "lookup failed")
		return
	}

	// Audit M-5: the persisted error can carry upstream provider detail
	// (FetchLayer/LLM API bodies). Log the full text server-side and give
	// the client a generic message.
	errMsg := ""
	if row.Error.String != "" {
		log.Printf("handler: validation %s error detail: %s", row.ID, row.Error.String)
		errMsg = "Something went wrong while processing this validation."
	}

	writeJSON(w, http.StatusOK, statusResponse{
		ID:        row.ID,
		Status:    row.Status,
		Step:      row.Step.String,
		Error:     errMsg,
		Result:    omitEmptyJSON(row.Result),
		Summary:   omitEmptyJSON(row.Summary),
		CreatedAt: row.CreatedAt.Time.UTC().Format(time.RFC3339),
	})
}

// ---- GET /v1/validations/{id}/report (public) ----

// publicReport returns the Summary document (PublicReport shape) for a
// completed validation, with no auth, per PRD §4.2/§6.
func (h *Handlers) publicReport(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")

	row, err := h.store.GetPublicValidation(r.Context(), id)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			writeErr(w, http.StatusNotFound, "report not found")
			return
		}
		writeErr(w, http.StatusInternalServerError, "lookup failed")
		return
	}
	if row.Status != StatusCompleted || len(row.Summary) == 0 || string(row.Summary) == "{}" {
		writeErr(w, http.StatusNotFound, "report not ready")
		return
	}

	// The stored Summary already carries validation_id/idea/clusters/etc.
	// Re-marshal through the typed struct (not verbatim): rows persisted by
	// older builds can carry nil slices as JSON null (cold-case reports did
	// exactly that), and the frontend calls .length/.map on these fields —
	// null crashed /reports/[id] with a 500. Normalizing to empty arrays
	// heals already-stored rows with no data migration.
	var summary Summary
	if err := json.Unmarshal(row.Summary, &summary); err != nil {
		writeErr(w, http.StatusInternalServerError, "corrupt report")
		return
	}
	if summary.KeyFindings == nil {
		summary.KeyFindings = []string{}
	}
	if summary.SpendingEvidence == nil {
		summary.SpendingEvidence = []string{}
	}
	if summary.PainPoints == nil {
		summary.PainPoints = []string{}
	}
	writeJSON(w, http.StatusOK, summary)
}

// ---- GET /v1/dashboard/validations ----

type validationListItem struct {
	ID           string `json:"id"`
	Idea         string `json:"idea"`
	Status       string `json:"status"`
	DemandSignal string `json:"demand_signal,omitempty"`
	ReportURL    string `json:"report_url"`
	CreatedAt    string `json:"created_at"`
}

// listResponse matches web/src/lib/types.ts ListResponse:
// { validations, total, page, per_page, total_pages }.
type listResponse struct {
	Validations []validationListItem `json:"validations"`
	Total       int64                `json:"total"`
	Page        int                  `json:"page"`
	PerPage     int                  `json:"per_page"`
	TotalPages  int                  `json:"total_pages"`
}

func (h *Handlers) dashboard(w http.ResponseWriter, r *http.Request) {
	user := auth.FromContext(r.Context())
	if user == nil {
		writeErr(w, http.StatusUnauthorized, "unauthenticated")
		return
	}

	// Pagination bounds (audit M-4): reject non-numeric values instead of
	// silently coercing to 1, and clamp the page so (page-1)*perPage can
	// never wrap int32's negative range on the way to the SQL OFFSET.
	page, err := strconv.Atoi(r.URL.Query().Get("page"))
	if r.URL.Query().Get("page") != "" && err != nil {
		writeErr(w, http.StatusBadRequest, "page must be a positive integer")
		return
	}
	if page < 1 {
		page = 1
	}
	const perPage = 20
	const maxPage = 1000
	if page > maxPage {
		page = maxPage
	}

	rows, err := h.store.ListByUser(r.Context(), user.ID, perPage+1, int32((page-1)*perPage))
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "list failed")
		return
	}
	hasMore := len(rows) > perPage
	if hasMore {
		rows = rows[:perPage]
	}

	items := make([]validationListItem, 0, len(rows))
	for _, row := range rows {
		// demand_signal comes from the summary doc when present.
		ds := ""
		if len(row.Summary) > 0 {
			var s Summary
			if json.Unmarshal(row.Summary, &s) == nil {
				ds = s.DemandSignal
			}
		}
		items = append(items, validationListItem{
			ID:           row.ID,
			Idea:         row.Idea,
			Status:       row.Status,
			DemandSignal: ds,
			ReportURL:    "/reports/" + row.ID,
			CreatedAt:    row.CreatedAt.Time.UTC().Format(time.RFC3339),
		})
	}

	// Total needs a count; one extra row detected pagination bounds. The
	// frontend only uses total for the header line and total_pages for the
	// pager, so derive both from what we fetched (hasMore => at least one
	// more page) without a second count query at v1 volumes.
	total := int64((page-1)*perPage + len(rows))
	if hasMore {
		total++ // at least one more
	}
	totalPages := 1
	if total > 0 {
		totalPages = int((total + perPage - 1) / perPage)
	}

	writeJSON(w, http.StatusOK, listResponse{
		Validations: items,
		Total:       total,
		Page:        page,
		PerPage:     perPage,
		TotalPages:  totalPages,
	})
}

// ---- GET /v1/me ----

// meResponse matches web/src/lib/types.ts Me: { id, email }.
type meResponse struct {
	ID    string `json:"id"`
	Email string `json:"email"`
}

func (h *Handlers) me(w http.ResponseWriter, r *http.Request) {
	user := auth.FromContext(r.Context())
	if user == nil {
		writeErr(w, http.StatusUnauthorized, "unauthenticated")
		return
	}
	writeJSON(w, http.StatusOK, meResponse{ID: user.ID, Email: user.Email})
}

// ---- helpers ----

func writeJSON(w http.ResponseWriter, status int, body any) {
	httpx.WriteJSON(w, status, body)
}

// omitEmptyJSON turns Go's default "{}" / "[]" JSONB defaults into omitted
// fields so the frontend only sees documents that exist.
func omitEmptyJSON(raw []byte) json.RawMessage {
	s := strings.TrimSpace(string(raw))
	if s == "" || s == "{}" || s == "[]" || s == "null" {
		return nil
	}
	return json.RawMessage(raw)
}

func writeErr(w http.ResponseWriter, status int, msg string) {
	httpx.WriteJSON(w, status, map[string]string{"error": msg})
}
