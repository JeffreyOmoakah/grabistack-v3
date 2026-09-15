package reddit

import (
	"context"
	"encoding/json"
	"log"
	"time"
)

// TrackedSource wraps any Source with the cost controls from PRD v3.1 §5/§7:
// a request-hash cache (hit = zero credits), a hard per-run budget, and
// fetch_usage accounting. The pipeline depends on this type, not on
// FetchLayerClient directly, so behavior is identical for any Source.
type TrackedSource struct {
	inner   Source
	cache   CacheStore
	budget  *Budget
	usage   UsageRecorder
	nowFunc func() time.Time
}

// UsageRecorder persists one fetch_usage row per tracked call.
type UsageRecorder interface {
	RecordFetchUsage(ctx context.Context, validationID, endpoint string, cached, blocked bool, statusCode, latencyMs int) error
}

// NewTrackedSource decorates inner with cache + budget + usage accounting.
func NewTrackedSource(inner Source, cache CacheStore, budget *Budget, usage UsageRecorder) *TrackedSource {
	return &TrackedSource{inner: inner, cache: cache, budget: budget, usage: usage, nowFunc: time.Now}
}

func (t *TrackedSource) record(ctx context.Context, ep Endpoint, validationID string, cached, blocked bool, latency time.Duration) {
	if t.usage == nil || validationID == "" {
		return
	}
	err := t.usage.RecordFetchUsage(ctx, string(validationID), string(ep), cached, blocked, 0, int(latency.Milliseconds()))
	if err != nil {
		log.Printf("trackedsource: usage row failed: %v", err) // accounting must not break the pipeline
	}
}

// take spends budget for a live call.
func (t *TrackedSource) take(ep Endpoint) error { return t.budget.Take(ep) }

// cacheGet looks up the cache, tolerating a nil store (always a miss then).
func (t *TrackedSource) cacheGet(ctx context.Context, key string) (CacheEntry, error) {
	if t.cache == nil {
		return CacheEntry{}, ErrCacheMiss
	}
	return t.cache.GetFetchCache(ctx, key)
}

// Search implements Source with cache → budget → live → store.
func (t *TrackedSource) Search(ctx context.Context, validationID string, p SearchPostsParams) (SearchPostsResult, error) {
	const ep = EpSearch
	params := map[string]any{"query": p.Query, "subreddit": p.Subreddit, "sort": p.Sort, "time": p.Time, "limit": p.Limit, "pages": p.Pages}
	key := CacheKey(string(ep), params)

	if entry, err := t.cacheGet(ctx, key); err == nil {
		var res SearchPostsResult
		if json.Unmarshal(entry.Response, &res) == nil {
			t.record(ctx, ep, validationID, true, entry.Blocked, 0)
			return res, nil
		}
	}

	start := t.nowFunc()
	if err := t.take(ep); err != nil {
		return SearchPostsResult{}, err
	}
	res, err := t.inner.Search(ctx, p)
	latency := t.nowFunc().Sub(start)
	if err == nil {
		t.store(ctx, key, string(ep), params, res, res.Blocked)
	}
	t.record(ctx, ep, validationID, false, res.Blocked, latency)
	return res, err
}

// SearchComments implements Source with cache → budget → live → store.
func (t *TrackedSource) SearchComments(ctx context.Context, validationID string, p SearchCommentsParams) (SearchCommentsResult, error) {
	const ep = EpSearchComments
	params := map[string]any{"query": p.Query, "subreddit": p.Subreddit, "sort": p.Sort, "time": p.Time, "limit": p.Limit, "pages": p.Pages}
	key := CacheKey(string(ep), params)

	if entry, err := t.cacheGet(ctx, key); err == nil {
		var res SearchCommentsResult
		if json.Unmarshal(entry.Response, &res) == nil {
			t.record(ctx, ep, validationID, true, entry.Blocked, 0)
			return res, nil
		}
	}

	start := t.nowFunc()
	if err := t.take(ep); err != nil {
		return SearchCommentsResult{}, err
	}
	res, err := t.inner.SearchComments(ctx, p)
	latency := t.nowFunc().Sub(start)
	if err == nil {
		t.store(ctx, key, string(ep), params, res, res.Blocked)
	}
	t.record(ctx, ep, validationID, false, res.Blocked, latency)
	return res, err
}

// SearchCommunities implements Source with cache → budget → live → store.
func (t *TrackedSource) SearchCommunities(ctx context.Context, validationID string, p SearchCommunitiesParams) (SearchCommunitiesResult, error) {
	const ep = EpSearchCommunities
	params := map[string]any{"query": p.Query, "limit": p.Limit, "pages": p.Pages}
	key := CacheKey(string(ep), params)

	if entry, err := t.cacheGet(ctx, key); err == nil {
		var res SearchCommunitiesResult
		if json.Unmarshal(entry.Response, &res) == nil {
			t.record(ctx, ep, validationID, true, entry.Blocked, 0)
			return res, nil
		}
	}

	start := t.nowFunc()
	if err := t.take(ep); err != nil {
		return SearchCommunitiesResult{}, err
	}
	res, err := t.inner.SearchCommunities(ctx, p)
	latency := t.nowFunc().Sub(start)
	if err == nil {
		t.store(ctx, key, string(ep), params, res, res.Blocked)
	}
	t.record(ctx, ep, validationID, false, res.Blocked, latency)
	return res, err
}

// CommunityDetails implements Source with cache → budget → live → store.
func (t *TrackedSource) CommunityDetails(ctx context.Context, validationID string, p CommunityDetailsParams) (CommunityDetailsResult, error) {
	const ep = EpCommunityDetails
	params := map[string]any{"subreddit": p.Subreddit}
	key := CacheKey(string(ep), params)

	if entry, err := t.cacheGet(ctx, key); err == nil {
		var res CommunityDetailsResult
		if json.Unmarshal(entry.Response, &res) == nil {
			t.record(ctx, ep, validationID, true, entry.Blocked, 0)
			return res, nil
		}
	}

	start := t.nowFunc()
	if err := t.take(ep); err != nil {
		return CommunityDetailsResult{}, err
	}
	res, err := t.inner.CommunityDetails(ctx, p)
	latency := t.nowFunc().Sub(start)
	if err == nil {
		t.store(ctx, key, string(ep), params, res, res.Blocked)
	}
	t.record(ctx, ep, validationID, false, res.Blocked, latency)
	return res, err
}

// PostThread implements Source with cache → budget → live → store.
func (t *TrackedSource) PostThread(ctx context.Context, validationID string, p PostThreadParams) (PostThreadResult, error) {
	const ep = EpPost
	params := map[string]any{"url": p.URL, "depth": p.Depth, "pages": p.Pages}
	key := CacheKey(string(ep), params)

	if entry, err := t.cacheGet(ctx, key); err == nil {
		var res PostThreadResult
		if json.Unmarshal(entry.Response, &res) == nil {
			t.record(ctx, ep, validationID, true, entry.Blocked, 0)
			return res, nil
		}
	}

	start := t.nowFunc()
	if err := t.take(ep); err != nil {
		return PostThreadResult{}, err
	}
	res, err := t.inner.PostThread(ctx, p)
	latency := t.nowFunc().Sub(start)
	if err == nil {
		t.store(ctx, key, string(ep), params, res, res.Blocked)
	}
	t.record(ctx, ep, validationID, false, res.Blocked, latency)
	return res, err
}

// store persists the result JSON (items and envelope diagnostics) under its
// request hash with the 24h TTL from PRD v3.1 §5.
func (t *TrackedSource) store(ctx context.Context, key, endpoint string, params any, result any, blocked bool) {
	blob, err := json.Marshal(result)
	if err != nil {
		return
	}
	paramsBlob, err := json.Marshal(params)
	if err != nil {
		return
	}
	if t.cache == nil {
		return
	}
	storeErr := t.cache.PutFetchCache(ctx, CacheEntry{Response: blob, Blocked: blocked}, key, endpoint, paramsBlob, 24*time.Hour)
	if storeErr != nil {
		log.Printf("trackedsource: cache store failed: %v", storeErr)
	}
}
