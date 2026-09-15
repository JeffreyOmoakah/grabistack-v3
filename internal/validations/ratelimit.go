package validations

import (
	"net/http"
	"sync"
	"time"

	"github.com/JeffreyOmoakah/grabistack-v3/internal/auth"
)

// RateLimiter is a per-key token bucket (audit H-3). Keys are user IDs on
// authenticated routes (the proxy edge adds per-IP coverage). Buckets refill
// continuously at rpm/60 tokens per second up to a burst of rpm, so a burst
// is absorbed but a sustained flood is rejected. Idle buckets are dropped so
// the map cannot grow without bound.
type RateLimiter struct {
	mu      sync.Mutex
	rpm     int
	buckets map[string]*bucket
	now     func() time.Time
}

type bucket struct {
	tokens float64
	last   time.Time
}

// NewRateLimiter allows rpm requests per key per minute, bursting up to rpm.
func NewRateLimiter(rpm int) *RateLimiter {
	if rpm <= 0 {
		rpm = 30
	}
	return &RateLimiter{rpm: rpm, buckets: map[string]*bucket{}, now: time.Now}
}

// Allow reports whether one request for key is permitted and consumes a
// token when it is.
func (rl *RateLimiter) Allow(key string) bool {
	rl.mu.Lock()
	defer rl.mu.Unlock()

	now := rl.now()
	// Drop idle buckets (no refill for 10 minutes) to bound memory.
	if len(rl.buckets) > 1024 {
		for k, b := range rl.buckets {
			if now.Sub(b.last) > 10*time.Minute {
				delete(rl.buckets, k)
			}
		}
	}

	b, ok := rl.buckets[key]
	if !ok {
		rl.buckets[key] = &bucket{tokens: float64(rl.rpm) - 1, last: now}
		return true
	}
	refill := now.Sub(b.last).Seconds() * float64(rl.rpm) / 60.0
	b.tokens = minFloat(float64(rl.rpm), b.tokens+refill)
	b.last = now
	if b.tokens < 1 {
		return false
	}
	b.tokens--
	return true
}

func minFloat(a, b float64) float64 {
	if a < b {
		return a
	}
	return b
}

// RateLimit wraps a handler with a per-user token bucket. It must sit after
// the auth middleware so the user is resolved. 429s are silent-by-default
// responses, but we log at a coarse level for ops visibility.
func (rl *RateLimiter) RateLimit(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user := auth.FromContext(r.Context())
		key := "anon"
		if user != nil {
			key = user.ID
		}
		if !rl.Allow(key) {
			writeErr(w, http.StatusTooManyRequests, "Too many requests — slow down.")
			return
		}
		next.ServeHTTP(w, r)
	})
}
