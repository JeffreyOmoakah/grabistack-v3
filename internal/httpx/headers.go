// Package httpx holds small shared HTTP plumbing for the Grabistack API.
package httpx

import (
	"encoding/json"
	"net/http"
)

// SecureHeaders sets the audit M-1 baseline on every response:
// no MIME sniffing, no framing, a conservative referrer policy, and
// explicit charset on JSON responses.
func SecureHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "strict-origin-when-cross-origin")
		next.ServeHTTP(w, r)
	})
}

// WriteJSON is the one JSON writer for handlers: explicit
// "application/json; charset=utf-8", no-store caching, security headers
// redundant with the middleware (handlers are also used standalone in
// tests). Handlers across packages alias their writeJSON helpers to this.
func WriteJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(status)
	enc := json.NewEncoder(w)
	_ = enc.Encode(body)
}
