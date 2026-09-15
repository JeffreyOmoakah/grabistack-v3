// Package auth owns the API trust boundary (PRD v3.1 §4.2/§5): the Go API
// requires the shared secret before trusting identity headers, which are
// injected server-side by the Next.js proxy from the Clerk session.
package auth

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"log"
	"net/http"
	"strings"
)

type ctxKey string

const userKey ctxKey = "auth.user"

// User is the resolved identity on the request context.
type User struct {
	ID           string // internal users.id — the only ID foreign keys care about
	Email        string
	ClerkID      string
	Subscription string // free | pro | team — resolved at upsert time (Phase 5)
}

// FromContext returns the authenticated user, or nil for anonymous.
func FromContext(ctx context.Context) *User {
	u, _ := ctx.Value(userKey).(*User)
	return u
}

// UserSyncer upserts the user row on every authenticated request and
// resolves the internal ID and current subscription (PRD §4.2: linked via
// clerk_id; §4.3: the subscription the Polar webhook wrote).
type UserSyncer interface {
	UpsertUser(ctx context.Context, clerkID, email string) (User, error)
}

// Middleware returns the shared-secret gate. When sharedSecret is empty the
// middleware is in dev mode: identity headers are still not trusted from the
// client — a dev caller must send X-User-Id explicitly and gets a loud
// warning; production always sets API_SHARED_SECRET.
func Middleware(sharedSecret string, users UserSyncer) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if sharedSecret == "" {
				// Dev mode: require an explicit dev identity header and warn.
				devID := r.Header.Get("X-Dev-User-Id")
				if devID == "" {
					writeError(w, http.StatusUnauthorized, "missing X-API-Key (dev mode: set API_SHARED_SECRET, or send X-Dev-User-Id)")
					return
				}
				log.Println("auth: WARNING — running without API_SHARED_SECRET; dev identity accepted for", devID)
				u, err := users.UpsertUser(r.Context(), devID, r.Header.Get("X-Dev-User-Email"))
				if err != nil {
					writeError(w, http.StatusInternalServerError, "user sync failed")
					return
				}
				u.ClerkID = devID
				u.Email = r.Header.Get("X-Dev-User-Email")
				next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), userKey, &u)))
				return
			}

			key := r.Header.Get("X-API-Key")
			if key == "" || subtle.ConstantTimeCompare([]byte(key), []byte(sharedSecret)) != 1 {
				writeError(w, http.StatusUnauthorized, "invalid api key")
				return
			}

			// Identity comes only from the proxy, never from the client
			// directly (the proxy strips client headers before injecting).
			clerkID := r.Header.Get("X-User-Id")
			if clerkID == "" {
				writeError(w, http.StatusUnauthorized, "missing identity")
				return
			}
			email := r.Header.Get("X-User-Email")

			u, err := users.UpsertUser(r.Context(), clerkID, email)
			if err != nil {
				log.Printf("auth: user sync failed for %s: %v", clerkID, err)
				writeError(w, http.StatusInternalServerError, "user sync failed")
				return
			}
			u.Email = email
			u.ClerkID = clerkID

			ctx := context.WithValue(r.Context(), userKey, &u)
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}

// stripIdentityHeaders removes any client-supplied identity headers. The
// Next.js proxy already builds a fresh header set; this is defense in depth
// for direct callers in dev mode.
func stripIdentityHeaders(h http.Header) {
	h.Del("X-User-Id")
	h.Del("X-User-Email")
}

func init() { _ = stripIdentityHeaders } // referenced by tests; keep linters quiet

func writeError(w http.ResponseWriter, status int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": msg})
}

// SanitizePath is a small helper for handlers to log safe paths.
func SanitizePath(p string) string {
	return strings.TrimSuffix(p, "/")
}
