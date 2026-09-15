package billing

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/JeffreyOmoakah/grabistack-v3/internal/httpx"
)

// LinkedUser is the user a polar customer maps to.
type LinkedUser struct {
	ID string
}

// Store is the persistence surface the webhook receiver needs — a small
// interface declared here so billing stays independent of sqlc and tests
// can use doubles. *validations.Store_ satisfies it via adapters in the
// wiring layer.
type Store interface {
	RecordWebhookEvent(ctx context.Context, id, provider string) error
	DeleteWebhookEvent(ctx context.Context, id string) error
	SetUserSubscription(ctx context.Context, userID, subscription string, polarCustomerID *string) error
	FindUserByPolarCustomerID(ctx context.Context, polarCustomerID string) (LinkedUser, error)
	FindUserByEmail(ctx context.Context, email string) (LinkedUser, error)
}

// HandlerConfig wires the webhook receiver and checkout endpoint.
type HandlerConfig struct {
	WebhookSecret   string // POLAR_WEBHOOK_SECRET
	CheckoutBaseURL string // POLAR_CHECKOUT_BASE_URL (hosted checkout link)
	ProductIDPro    string // POLAR_PRODUCT_ID_PRO
	ProductIDTeam   string // POLAR_PRODUCT_ID_TEAM
}

// Handlers mounts POST /v1/billing/webhook and GET /v1/billing/checkout-url.
// The webhook route is intentionally public: its auth is the signature
// itself (INV-8), so it lives outside the shared-secret middleware group.
type Handlers struct {
	store Store
	cfg   HandlerConfig
	now   func() time.Time
}

func NewHandlers(store Store, cfg HandlerConfig) *Handlers {
	return &Handlers{store: store, cfg: cfg, now: time.Now}
}

// chiRouter is the routing subset billing needs.
type chiRouter interface {
	Post(pattern string, handlerFn http.HandlerFunc)
	Get(pattern string, handlerFn http.HandlerFunc)
}

// Register mounts billing routes on r. Patterns are relative to the
// mount point: the server mounts this inside its /v1 subtree.
func (h *Handlers) Register(r chiRouter) {
	r.Post("/billing/webhook", h.webhook)
	r.Get("/billing/checkout-url", h.checkoutURL)
}

// ---- event shapes ----

// polarEvent is the subset of Polar payloads we consume. `data` stays raw
// because customer/product ids appear in slightly different spots across
// event shapes and API versions.
type polarEvent struct {
	Type string          `json:"type"`
	Data json.RawMessage `json:"data"`
}

type polarSubscriptionData struct {
	CustomerID  string `json:"customer_id"` // snake_case (current API)
	CustomerID2 string `json:"customerId"`  // camelCase (older payloads)
	Customer    struct {
		ID    string `json:"id"`
		Email string `json:"email"`
	} `json:"customer"`
	ProductID string `json:"product_id"`
	PriceID   string `json:"price_id"`
	Product   *struct {
		ID string `json:"id"`
	} `json:"product"`
}

func (p *polarSubscriptionData) customerRef() (id, email string) {
	if p.Customer.ID != "" {
		return p.Customer.ID, p.Customer.Email
	}
	if p.CustomerID != "" {
		return p.CustomerID, ""
	}
	return p.CustomerID2, ""
}

func (p *polarSubscriptionData) productRef() string {
	if p.ProductID != "" {
		return p.ProductID
	}
	if p.Product != nil {
		return p.Product.ID
	}
	return p.PriceID
}

// applyEvent maps event types to subscription transitions. Unknown events
// are logged and accepted: Polar adds types over time, and non-2xx
// responses count toward the 10-strike endpoint disable.
func (h *Handlers) applyEvent(ctx context.Context, ev polarEvent) error {
	var d polarSubscriptionData
	if err := json.Unmarshal(ev.Data, &d); err != nil {
		return err
	}
	custID, email := d.customerRef()
	product := d.productRef()

	switch ev.Type {
	case "subscription.created", "subscription.updated", "subscription.active":
		return h.setSubscription(ctx, custID, email, h.tierForProduct(product))
	case "subscription.canceled", "subscription.revoked":
		// Downgrade tightens gates only; validations and reports stay.
		return h.setSubscription(ctx, custID, email, TierFree)
	default:
		log.Printf("billing: ignoring polar event %s", ev.Type)
		return nil
	}
}

// tierForProduct maps configured product ids to tiers. Unconfigured or
// empty product ids map to free — an unexpected product must never grant
// spend.
func (h *Handlers) tierForProduct(product string) string {
	switch product {
	case h.cfg.ProductIDPro:
		return TierPro
	case h.cfg.ProductIDTeam:
		return TierTeam
	default:
		return TierFree
	}
}

func (h *Handlers) setSubscription(ctx context.Context, custID, email, tier string) error {
	if custID != "" {
		if row, err := h.store.FindUserByPolarCustomerID(ctx, custID); err == nil {
			return h.store.SetUserSubscription(ctx, row.ID, tier, &custID)
		}
	}
	if email != "" {
		// Email fallback (audit M-3): this path is safe only because (a)
		// emails here come from the Polar customer record — the address the
		// buyer actually paid with — and (b) users.email is UNIQUE since
		// migration 004, so exactly one row can ever match. The proxy only
		// injects Clerk-session emails (currentUser()), so rows are
		// Clerk-verified identities.
		if row, err := h.store.FindUserByEmail(ctx, email); err == nil {
			var cid *string
			if custID != "" {
				cid = &custID
			}
			return h.store.SetUserSubscription(ctx, row.ID, tier, cid)
		}
	}
	// Purchase before first login: nothing to link yet. Log loudly; the
	// next authenticated upsert plus a Polar redelivery resolves it, or the
	// operator links the customer id manually.
	log.Printf("billing: polar event for unknown customer %q (%q); no user linked", custID, email)
	return nil
}

// ---- POST /v1/billing/webhook ----

func (h *Handlers) webhook(w http.ResponseWriter, r *http.Request) {
	raw, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if err != nil {
		writeBillingErr(w, http.StatusBadRequest, "unreadable body")
		return
	}

	// Verify before any parsing-for-handling (INV-8).
	id := r.Header.Get(HeaderID)
	ts := r.Header.Get(HeaderTimestamp)
	sig := r.Header.Get(HeaderSignature)
	if err := VerifyWebhook(id, ts, sig, raw, h.cfg.WebhookSecret, h.now()); err != nil {
		log.Printf("billing: webhook rejected: %v", err)
		writeBillingErr(w, http.StatusForbidden, "invalid signature")
		return
	}

	// Idempotency: insert-first. The PK makes replays no-ops (INV-9).
	if err := h.store.RecordWebhookEvent(r.Context(), id, "polar"); err != nil {
		if isDuplicate(err) {
			writeBillingOK(w) // replayed delivery: 202, no re-apply
			return
		}
		writeBillingErr(w, http.StatusInternalServerError, "could not record event")
		return
	}

	var ev polarEvent
	if err := json.Unmarshal(raw, &ev); err != nil {
		// Signed but unparseable: accept so Polar doesn't redeliver
		// endlessly, and surface the problem in logs.
		log.Printf("billing: signed webhook %s unparseable: %v", id, err)
		writeBillingOK(w)
		return
	}

	if err := h.applyEvent(r.Context(), ev); err != nil {
		log.Printf("billing: webhook %s apply failed: %v", id, err)
		// Roll back the idempotency row so Polar's retry can re-apply.
		_ = h.store.DeleteWebhookEvent(r.Context(), id)
		writeBillingErr(w, http.StatusInternalServerError, "event handling failed")
		return
	}

	writeBillingOK(w)
}

// ---- GET /v1/billing/checkout-url ----

// checkoutResponse points the frontend at the Polar hosted checkout. The
// URL is composed from env config; swapping in the Polar REST
// create-checkout-session call later is isolated to this handler.
type checkoutResponse struct {
	URL     string `json:"url"`
	Product string `json:"product"`
}

func (h *Handlers) checkoutURL(w http.ResponseWriter, r *http.Request) {
	tier := strings.ToLower(r.URL.Query().Get("tier"))
	var product string
	switch tier {
	case TierPro:
		product = h.cfg.ProductIDPro
	case TierTeam:
		product = h.cfg.ProductIDTeam
	default:
		writeBillingErr(w, http.StatusBadRequest, "tier must be pro or team")
		return
	}
	if product == "" || h.cfg.CheckoutBaseURL == "" {
		writeBillingErr(w, http.StatusServiceUnavailable, "billing is not configured yet")
		return
	}
	writeBillingJSON(w, checkoutResponse{
		URL:     h.cfg.CheckoutBaseURL + "?products=" + product,
		Product: product,
	})
}

// ---- helpers ----

func isDuplicate(err error) bool {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		return pgErr.Code == "23505" // unique_violation
	}
	return false
}

func writeBillingOK(w http.ResponseWriter) {
	httpx.WriteJSON(w, http.StatusAccepted, map[string]string{"status": "accepted"})
}

func writeBillingJSON(w http.ResponseWriter, body any) {
	httpx.WriteJSON(w, http.StatusOK, body)
}

func writeBillingErr(w http.ResponseWriter, status int, msg string) {
	httpx.WriteJSON(w, status, map[string]string{"error": msg})
}
