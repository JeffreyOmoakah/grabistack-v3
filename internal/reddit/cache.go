package reddit

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

// ErrCacheMiss is returned by CacheStore when no fresh entry exists.
var ErrCacheMiss = errors.New("reddit: cache miss")

// CacheEntry is one fetch_cache row, domain-shaped.
type CacheEntry struct {
	Response []byte // stored result JSON (items-only, never the full envelope)
	Blocked  bool
}

// CacheStore persists fetch responses keyed by request hash (INV-2).
type CacheStore interface {
	GetFetchCache(ctx context.Context, requestHash string) (CacheEntry, error)
	PutFetchCache(ctx context.Context, entry CacheEntry, requestHash, endpoint string, params json.RawMessage, ttl time.Duration) error
}

// CacheKey builds the fetch_cache primary key: sha256(endpoint + canonical
// JSON of params). Canonicalization sorts map keys so the same logical
// request built twice hashes identically (INV-2).
func CacheKey(endpoint string, params any) string {
	blob, err := json.Marshal(params) // Go marshals map keys sorted
	if err != nil {
		blob = []byte(fmt.Sprintf("%v", params))
	}
	sum := sha256.Sum256(append([]byte(endpoint), blob...))
	return hex.EncodeToString(sum[:])
}
