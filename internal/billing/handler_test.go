package billing

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
)

// ---- fakes ----

type fakeBillingStore struct {
	mu            sync.Mutex
	recordedIDs   map[string]bool
	failRecord    bool // force RecordWebhookEvent failure
	subs          map[string]string
	linkedByCust  map[string]string
	linkedByEmail map[string]string
}

func newFakeBillingStore() *fakeBillingStore {
	return &fakeBillingStore{
		recordedIDs:   map[string]bool{},
		subs:          map[string]string{},
		linkedByCust:  map[string]string{},
		linkedByEmail: map[string]string{},
	}
}

func (f *fakeBillingStore) RecordWebhookEvent(ctx context.Context, id, provider string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failRecord {
		return errors.New("db down")
	}
	if f.recordedIDs[id] {
		return &pgconn.PgError{Code: "23505", Message: "duplicate key"} // unique_violation
	}
	f.recordedIDs[id] = true
	return nil
}

func (f *fakeBillingStore) DeleteWebhookEvent(ctx context.Context, id string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.recordedIDs, id)
	return nil
}

func (f *fakeBillingStore) SetUserSubscription(ctx context.Context, userID, subscription string, polarCustomerID *string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.subs[userID] = subscription
	return nil
}

func (f *fakeBillingStore) FindUserByPolarCustomerID(ctx context.Context, polarCustomerID string) (LinkedUser, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if id, ok := f.linkedByCust[polarCustomerID]; ok {
		return LinkedUser{ID: id}, nil
	}
	return LinkedUser{}, errors.New("not found")
}

func (f *fakeBillingStore) FindUserByEmail(ctx context.Context, email string) (LinkedUser, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if id, ok := f.linkedByByEmailSafe(email); ok {
		return LinkedUser{ID: id}, nil
	}
	return LinkedUser{}, errors.New("not found")
}

func (f *fakeBillingStore) linkedByByEmailSafe(email string) (string, bool) {
	id, ok := f.linkedByEmail[email]
	return id, ok
}

// ---- test rig ----

func newWebhookServer(t *testing.T, store *fakeBillingStore) *httptest.Server {
	t.Helper()
	return newWebhookServerAt(t, store, "/v1")
}

// newWebhookServerAt mounts billing under the given prefix, mirroring the
// server's /v1 subtree mount.
func newWebhookServerAt(t *testing.T, store *fakeBillingStore, prefix string) *httptest.Server {
	t.Helper()
	h := NewHandlers(store, HandlerConfig{
		WebhookSecret:   testSecret,
		CheckoutBaseURL: "https://polar.sh/checkout",
		ProductIDPro:    "prod_pro_123",
		ProductIDTeam:   "prod_team_456",
	})
	mux := http.NewServeMux()
	h.Register(adapter{mux, prefix})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

// adapter maps the chi-style router billing uses onto http.ServeMux,
// joining the mount prefix with the relative pattern.
type adapter struct {
	mux    *http.ServeMux
	prefix string
}

func (a adapter) Post(pattern string, fn http.HandlerFunc) {
	a.mux.HandleFunc("POST "+a.prefix+pattern, fn)
}

func (a adapter) Get(pattern string, fn http.HandlerFunc) {
	a.mux.HandleFunc("GET "+a.prefix+pattern, fn)
}

// signedRequest builds a correctly signed webhook request for the fixture.
func signedRequest(t *testing.T, srv *httptest.Server, id string, body []byte, scheme string, signedAt time.Time) *http.Request {
	t.Helper()
	ts := itoa(signedAt.Unix())
	sig := SignWebhook(id, ts, body, testSecret, scheme)
	req, err := http.NewRequest(http.MethodPost, srv.URL+"/v1/billing/webhook", strings.NewReader(string(body)))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set(HeaderID, id)
	req.Header.Set(HeaderTimestamp, ts)
	req.Header.Set(HeaderSignature, sig)
	return req
}

func subscriptionPayload(eventType, custID, email, product string) []byte {
	payload := map[string]any{
		"type": eventType,
		"data": map[string]any{
			"customer_id": custID,
			"customer":    map[string]any{"id": custID, "email": email},
			"product_id":  product,
		},
	}
	b, _ := json.Marshal(payload)
	return b
}

// ---- webhook tests ----

func TestWebhook_SignatureVerified_AppliesUpgrade(t *testing.T) {
	store := newFakeBillingStore()
	store.linkedByCust["cust_1"] = "user_1"
	srv := newWebhookServer(t, store)

	now := time.Now().UTC()
	body := subscriptionPayload("subscription.created", "cust_1", "", "prod_pro_123")
	res, err := http.DefaultClient.Do(signedRequest(t, srv, "evt_1", body, "std", now))
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusAccepted {
		t.Fatalf("status = %d, want 202", res.StatusCode)
	}
	if store.subs["user_1"] != TierPro {
		t.Fatalf("subscription = %q, want pro", store.subs["user_1"])
	}
}

func TestWebhook_BadSignature_403_NoStateChange(t *testing.T) {
	store := newFakeBillingStore()
	store.linkedByCust["cust_1"] = "user_1"
	srv := newWebhookServer(t, store)

	now := time.Now().UTC()
	body := subscriptionPayload("subscription.created", "cust_1", "", "prod_pro_123")
	req := signedRequest(t, srv, "evt_bad", body, "std", now)
	req.Header.Set(HeaderSignature, "v1,AAAA") // garbage signature
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusForbidden {
		t.Fatalf("status = %d, want 403", res.StatusCode)
	}
	if len(store.subs) != 0 {
		t.Fatal("a rejected webhook must never change state (INV-8)")
	}
}

func TestWebhook_ReplayedDelivery_Idempotent(t *testing.T) {
	store := newFakeBillingStore()
	store.linkedByCust["cust_1"] = "user_1"
	srv := newWebhookServer(t, store)

	now := time.Now().UTC()
	body := subscriptionPayload("subscription.created", "cust_1", "", "prod_pro_123")

	for i := 0; i < 3; i++ {
		res, err := http.DefaultClient.Do(signedRequest(t, srv, "evt_same", body, "std", now))
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode != http.StatusAccepted {
			t.Fatalf("delivery %d: status = %d, want 202", i+1, res.StatusCode)
		}
	}
	if store.subs["user_1"] != TierPro {
		t.Fatalf("subscription = %q, want pro", store.subs["user_1"])
	}
	// SetUserSubscription is an upsert, so triple-apply would be invisible;
	// assert the idempotency marker itself: exactly one recorded event.
	if len(store.recordedIDs) != 1 {
		t.Fatalf("recorded events = %d, want 1 (replays must no-op)", len(store.recordedIDs))
	}
}

func TestWebhook_CanceledEvent_DowngradesToFree(t *testing.T) {
	store := newFakeBillingStore()
	store.linkedByCust["cust_1"] = "user_1"
	store.subs["user_1"] = TierPro
	srv := newWebhookServer(t, store)

	now := time.Now().UTC()
	body := subscriptionPayload("subscription.canceled", "cust_1", "", "prod_pro_123")
	res, err := http.DefaultClient.Do(signedRequest(t, srv, "evt_cxl", body, "std", now))
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if store.subs["user_1"] != TierFree {
		t.Fatalf("subscription = %q, want free after cancel", store.subs["user_1"])
	}
}

func TestWebhook_UnknownEventType_AcceptedNoOp(t *testing.T) {
	store := newFakeBillingStore()
	srv := newWebhookServer(t, store)

	now := time.Now().UTC()
	body := []byte(`{"type":"order.paid","data":{}}`)
	res, err := http.DefaultClient.Do(signedRequest(t, srv, "evt_unknown", body, "std", now))
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusAccepted {
		t.Fatalf("unknown events must be accepted, got %d", res.StatusCode)
	}
	if len(store.subs) != 0 {
		t.Fatal("unknown event must not change state")
	}
}

func TestWebhook_UnknownProduct_MapsToFreeNeverGrantsSpend(t *testing.T) {
	store := newFakeBillingStore()
	store.linkedByCust["cust_1"] = "user_1"
	srv := newWebhookServer(t, store)

	now := time.Now().UTC()
	body := subscriptionPayload("subscription.created", "cust_1", "", "prod_something_else")
	res, err := http.DefaultClient.Do(signedRequest(t, srv, "evt_unk", body, "std", now))
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if store.subs["user_1"] != TierFree {
		t.Fatalf("unconfigured product must map to free, got %q", store.subs["user_1"])
	}
}

func TestWebhook_EmailFallbackLinksPreLinkCustomer(t *testing.T) {
	store := newFakeBillingStore()
	store.linkedByEmail["founder@example.com"] = "user_2"
	srv := newWebhookServer(t, store)

	now := time.Now().UTC()
	body := subscriptionPayload("subscription.created", "cust_new", "founder@example.com", "prod_pro_123")
	res, err := http.DefaultClient.Do(signedRequest(t, srv, "evt_email", body, "std", now))
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if store.subs["user_2"] != TierPro {
		t.Fatalf("email fallback must link the user, got %q", store.subs["user_2"])
	}
}

func TestWebhook_UnlinkableCustomer_AcceptedAndLogged(t *testing.T) {
	store := newFakeBillingStore()
	srv := newWebhookServer(t, store)

	now := time.Now().UTC()
	body := subscriptionPayload("subscription.created", "cust_ghost", "ghost@example.com", "prod_pro_123")
	res, err := http.DefaultClient.Do(signedRequest(t, srv, "evt_ghost", body, "std", now))
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	// Pre-signup purchase: accepted (Polar stops retrying), nothing linked.
	if res.StatusCode != http.StatusAccepted {
		t.Fatalf("status = %d, want 202", res.StatusCode)
	}
	if len(store.subs) != 0 {
		t.Fatal("nothing should be linked for an unknown customer")
	}
}

func TestWebhook_RecordFailure_500(t *testing.T) {
	store := newFakeBillingStore()
	store.failRecord = true
	srv := newWebhookServer(t, store)

	now := time.Now().UTC()
	body := subscriptionPayload("subscription.created", "cust_1", "", "prod_pro_123")
	res, err := http.DefaultClient.Do(signedRequest(t, srv, "evt_dbfail", body, "std", now))
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500", res.StatusCode)
	}
}

// ---- checkout-url tests ----

func TestCheckoutURL_ProAndTeam(t *testing.T) {
	store := newFakeBillingStore()
	srv := newWebhookServer(t, store)

	for tier, product := range map[string]string{"pro": "prod_pro_123", "team": "prod_team_456"} {
		res, err := http.Get(srv.URL + "/v1/billing/checkout-url?tier=" + tier)
		if err != nil {
			t.Fatal(err)
		}
		var body struct {
			URL     string `json:"url"`
			Product string `json:"product"`
		}
		_ = json.NewDecoder(res.Body).Decode(&body)
		res.Body.Close()
		want := "https://polar.sh/checkout?products=" + product
		if body.URL != want {
			t.Fatalf("tier %s: url = %q, want %q", tier, body.URL, want)
		}
	}
}

func TestCheckoutURL_Unconfigured_503(t *testing.T) {
	h := NewHandlers(newFakeBillingStore(), HandlerConfig{WebhookSecret: testSecret})
	mux := http.NewServeMux()
	h.Register(adapter{mux, "/v1"})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	res, err := http.Get(srv.URL + "/v1/billing/checkout-url?tier=pro")
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("unconfigured billing must 503, got %d", res.StatusCode)
	}
}

func TestCheckoutURL_BadTier_400(t *testing.T) {
	store := newFakeBillingStore()
	srv := newWebhookServer(t, store)

	res, err := http.Get(srv.URL + "/v1/billing/checkout-url?tier=enterprise")
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusBadRequest {
		t.Fatalf("bad tier must 400, got %d", res.StatusCode)
	}
}

var _ = io.Discard // keep io imported if assertions change
