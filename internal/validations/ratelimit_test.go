package validations

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/JeffreyOmoakah/grabistack-v3/internal/auth"
)

// ---- RateLimiter ----

func TestRateLimiter_BurstThenReject(t *testing.T) {
	rl := NewRateLimiter(3)
	for i := 0; i < 3; i++ {
		if !rl.Allow("u1") {
			t.Fatalf("request %d within burst should pass", i+1)
		}
	}
	if rl.Allow("u1") {
		t.Fatal("4th immediate request should be rejected")
	}
	if !rl.Allow("u2") {
		t.Fatal("other keys are independent buckets")
	}
}

func TestRateLimiter_RefillsOverTime(t *testing.T) {
	rl := NewRateLimiter(60) // 1 token/second
	base := time.Now()
	rl.now = func() time.Time { return base }
	for i := 0; i < 60; i++ {
		rl.Allow("u1")
	}
	if rl.Allow("u1") {
		t.Fatal("bucket drained; request should fail")
	}
	rl.now = func() time.Time { return base.Add(3 * time.Second) } // +3 tokens
	if !rl.Allow("u1") {
		t.Fatal("refilled token should allow a request")
	}
}

func TestRateLimiter_IdleBucketsEvicted(t *testing.T) {
	rl := NewRateLimiter(5)
	base := time.Now()
	rl.now = func() time.Time { return base }
	for i := 0; i < 2000; i++ {
		rl.Allow("user")
	}
	rl.now = func() time.Time { return base.Add(20 * time.Minute) }
	rl.Allow("fresh") // triggers eviction pass
	rl.mu.Lock()
	n := len(rl.buckets)
	rl.mu.Unlock()
	if n > 10 {
		t.Fatalf("idle buckets should be evicted; %d remain", n)
	}
}

func TestRateLimitMiddleware_429(t *testing.T) {
	rl := NewRateLimiter(1)
	handler := rl.RateLimit(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	req := httptest.NewRequest(http.MethodPost, "/v1/validations", nil)
	// Identity is injected by the middleware exactly as auth does: via the
	// package-private ctx key, which this in-package test can use directly.
	type ctxKey string
	req = req.WithContext(context.WithValue(req.Context(), ctxKey("auth.user"), &auth.User{ID: "usr_x"}))

	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("first request: got %d, want 200", rec.Code)
	}
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusTooManyRequests {
		t.Fatalf("second immediate request: got %d, want 429", rec.Code)
	}
}

// ---- Worker: bounded queue + backpressure ----

func TestWorker_QueueFullBackpressure(t *testing.T) {
	svc := &Service{store: newFakeStore()}
	w := NewWorker(svc, context.Background(), 1)
	// cap = 1*8 = 8; fill it
	for i := 0; i < 8; i++ {
		if err := w.Enqueue(Job{ID: "j"}); err != nil {
			t.Fatalf("enqueue %d into empty queue should succeed: %v", i+1, err)
		}
	}
	if err := w.Enqueue(Job{ID: "overflow"}); !errors.Is(err, ErrQueueFull) {
		t.Fatalf("9th enqueue should return ErrQueueFull, got %v", err)
	}
}

// ---- Worker: panic recovery ----

type panickyStore struct{ fakeStore }

// UpdateStatus panics to simulate a bug blowing up mid-pipeline.
func (p *panickyStore) UpdateStatus(ctx context.Context, id, status, step string) error {
	panic("boom: simulated pipeline bug")
}

func (p *panickyStore) UpdateProgress(ctx context.Context, id, status, step string, queries, subreddits, result, summary json.RawMessage, errMsg *string) error {
	if status == StatusFailed {
		p.mu.Lock()
		p.failed = id
		p.mu.Unlock()
	}
	return nil
}

func TestWorker_RecoversPanicAndPersistsFailure(t *testing.T) {
	store := &panickyStore{fakeStore: *newFakeStore()}
	svc := &Service{store: store}
	w := NewWorker(svc, context.Background(), 1)

	// The revalidate path with a nil nowFunc dereferences a nil func — a
	// deterministic panic inside the pipeline goroutine.
	svc.nowFunc = nil
	_ = w.Enqueue(Job{ID: "panic_job", Revalidation: &RevalidationOpts{ParentID: "p"}})
	w.Drain(2 * time.Second)

	store.mu.Lock()
	defer store.mu.Unlock()
	if store.failed != "panic_job" {
		t.Fatalf("panic should persist failed state for panic_job; failed=%q", store.failed)
	}
}
