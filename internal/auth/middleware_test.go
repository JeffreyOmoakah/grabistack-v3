package auth

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

type fakeSyncer struct {
	calls int
	lastID,
	lastEmail string
	fail bool
}

func (f *fakeSyncer) UpsertUser(_ context.Context, clerkID, email string) (User, error) {
	if f.fail {
		return User{}, errors.New("db down")
	}
	f.calls++
	f.lastID = clerkID
	f.lastEmail = email
	return User{ID: "usr_1", Subscription: "free"}, nil
}

func serve(secret string, users UserSyncer, headers map[string]string) *httptest.ResponseRecorder {
	handler := Middleware(secret, users)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		u := FromContext(r.Context())
		if u == nil {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(u.ID))
	}))
	req := httptest.NewRequest(http.MethodPost, "/v1/validations", nil)
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	return rec
}

// Empty secret must fail closed for EVERY request — even one carrying forged
// identity headers — and must never upsert a user (audit H-1).
func TestMiddleware_EmptySecretFailsClosed(t *testing.T) {
	users := &fakeSyncer{}
	rec := serve("", users, map[string]string{
		"X-Dev-User-Id":    "attacker",
		"X-Dev-User-Email": "attacker@example.com",
		"X-User-Id":        "attacker",
		"X-User-Email":     "attacker@example.com",
	})
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("empty secret: got %d, want 503", rec.Code)
	}
	if users.calls != 0 {
		t.Fatalf("empty secret must not upsert users; got %d calls", users.calls)
	}
}

func TestMiddleware_RejectsBadOrMissingKey(t *testing.T) {
	users := &fakeSyncer{}
	for name, headers := range map[string]map[string]string{
		"missing key": {"X-User-Id": "u1"},
		"wrong key":   {"X-API-Key": "nope", "X-User-Id": "u1"},
	} {
		rec := serve("secret", users, headers)
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("%s: got %d, want 401", name, rec.Code)
		}
	}
	if users.calls != 0 {
		t.Fatalf("rejected requests must not sync users; got %d", users.calls)
	}
}

func TestMiddleware_AcceptsValidKeyAndInjectsIdentity(t *testing.T) {
	users := &fakeSyncer{}
	rec := serve("secret", users, map[string]string{
		"X-API-Key":    "secret",
		"X-User-Id":    "clerk_123",
		"X-User-Email": "dev@example.com",
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("valid key: got %d, want 200", rec.Code)
	}
	if rec.Body.String() != "usr_1" {
		t.Fatalf("handler should see the internal user id; got %q", rec.Body.String())
	}
	if users.lastID != "clerk_123" || users.lastEmail != "dev@example.com" {
		t.Fatalf("upsert got (%q, %q), want (clerk_123, dev@example.com)", users.lastID, users.lastEmail)
	}
}

func TestMiddleware_MissingIdentity(t *testing.T) {
	users := &fakeSyncer{}
	rec := serve("secret", users, map[string]string{"X-API-Key": "secret"})
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("valid key without identity: got %d, want 401", rec.Code)
	}
}

func TestMiddleware_UserSyncFailureIs500(t *testing.T) {
	users := &fakeSyncer{fail: true}
	rec := serve("secret", users, map[string]string{
		"X-API-Key": "secret",
		"X-User-Id": "clerk_123",
	})
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("sync failure: got %d, want 500", rec.Code)
	}
}
