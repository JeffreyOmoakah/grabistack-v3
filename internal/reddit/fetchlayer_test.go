package reddit

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"sync/atomic"
	"testing"
	"time"
)

// Tests run entirely off committed fixtures and httptest servers: zero live
// FetchLayer calls (INV-4 / AC-1 in docs/design/phase-0-1/design.md).

func loadFixture(t *testing.T, name string) []byte {
	t.Helper()
	raw, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatalf("load fixture %s: %v", name, err)
	}
	return raw
}

// newFixtureServer serves the given fixture bodies in order, one per request,
// recording every request path so tests can assert on endpoints and auth.
func newFixtureServer(t *testing.T, status []int, bodies [][]byte) (*httptest.Server, *[]http.Header, *[]string) {
	t.Helper()
	var headers []http.Header
	var paths []string
	idx := &atomic.Int64{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		i := int(idx.Load())
		idx.Add(1)
		paths = append(paths, r.URL.Path)
		headers = append(headers, r.Header.Clone())
		if i >= len(status) { // replay last response on overflow
			i = len(status) - 1
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status[i])
		_, _ = w.Write(bodies[i])
	}))
	t.Cleanup(srv.Close)
	return srv, &headers, &paths
}

func newTestClient(t *testing.T, base string) *FetchLayerClient {
	t.Helper()
	return NewFetchLayerClient(Config{
		APIKey:   "ss-test-key",
		BaseURL:  base,
		Timeout:  2 * time.Second,
		MaxRetry: 2,
	})
}

func TestSearchComments_FromLiveFixture(t *testing.T) {
	raw := loadFixture(t, "03_search_comments_alternative.json")
	srv, headers, paths := newFixtureServer(t, []int{200}, [][]byte{raw})
	c := newTestClient(t, srv.URL)

	res, err := c.SearchComments(context.Background(), SearchCommentsParams{
		Query: "bookkeeping", Sort: "relevance", Time: "all", Limit: 100, Pages: 3,
	})
	if err != nil {
		t.Fatalf("SearchComments: %v", err)
	}
	if res.Blocked {
		t.Fatal("fixture is not blocked, got Blocked=true")
	}
	if len(res.Comments) == 0 {
		t.Fatal("expected comments from fixture, got 0")
	}
	for _, cm := range res.Comments {
		if cm.ID == "" {
			t.Fatal("comment with empty ID (bare-id rule broken)")
		}
		if cm.Subreddit == "" {
			t.Fatal("comment search must denormalize subreddit")
		}
		if cm.Body == "" {
			t.Fatal("comment with empty body")
		}
	}
	// Auth header must be the Bearer key on every request (INV: credentials in env).
	if hs := (*headers)[0]; hs.Get("Authorization") != "Bearer ss-test-key" {
		t.Fatalf("wrong auth header: %q", hs.Get("Authorization"))
	}
	if (*paths)[0] != "/search-comments" {
		t.Fatalf("wrong endpoint path: %q", (*paths)[0])
	}
	t.Logf("mapped %d comments, first: r/%s score=%d", len(res.Comments),
		res.Comments[0].Subreddit, res.Comments[0].Score)
}

func TestSearchComments_ZeroResultQuery(t *testing.T) {
	// The literal-idea query fixture: a legitimate 200 with zero items.
	raw := loadFixture(t, "02_search_comments_primary.json")
	srv, _, _ := newFixtureServer(t, []int{200}, [][]byte{raw})
	c := newTestClient(t, srv.URL)

	res, err := c.SearchComments(context.Background(), SearchCommentsParams{Query: "exact idea text"})
	if err != nil {
		t.Fatalf("zero-result query must not error: %v", err)
	}
	if len(res.Comments) != 0 || res.Blocked {
		t.Fatalf("expected 0 comments not blocked, got %d blocked=%v", len(res.Comments), res.Blocked)
	}
}

func TestSearchPosts_FromLiveFixture(t *testing.T) {
	raw := loadFixture(t, "04_search_posts.json")
	srv, _, _ := newFixtureServer(t, []int{200}, [][]byte{raw})
	c := newTestClient(t, srv.URL)

	res, err := c.Search(context.Background(), SearchPostsParams{Query: "idea", Limit: 50, Pages: 2})
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if len(res.Posts) == 0 {
		t.Fatal("expected posts from fixture, got 0")
	}
	for _, p := range res.Posts {
		if p.Title == "" {
			t.Fatal("post with empty title")
		}
		if p.Subreddit == "" {
			t.Fatal("post with empty subreddit")
		}
	}
	t.Logf("mapped %d posts", len(res.Posts))
}

func TestSearchCommunities_FromLiveFixture(t *testing.T) {
	raw := loadFixture(t, "01_search_communities.json")
	srv, _, _ := newFixtureServer(t, []int{200}, [][]byte{raw})
	c := newTestClient(t, srv.URL)

	res, err := c.SearchCommunities(context.Background(), SearchCommunitiesParams{Query: "small business accounting", Limit: 25})
	if err != nil {
		t.Fatalf("SearchCommunities: %v", err)
	}
	if len(res.Communities) == 0 {
		t.Fatal("expected communities, got 0")
	}
	for _, cm := range res.Communities {
		if cm.Subreddit == "" {
			t.Fatal("community with empty subreddit name")
		}
	}
	t.Logf("mapped %d communities, first r/%s", len(res.Communities), res.Communities[0].Subreddit)
}

func TestCommunityDetails_FromLiveFixture(t *testing.T) {
	raw := loadFixture(t, "05_community_details.json")
	srv, _, _ := newFixtureServer(t, []int{200}, [][]byte{raw})
	c := newTestClient(t, srv.URL)

	res, err := c.CommunityDetails(context.Background(), CommunityDetailsParams{Subreddit: "nairobitechies"})
	if err != nil {
		t.Fatalf("CommunityDetails: %v", err)
	}
	if res.Details.MemberCount <= 0 {
		t.Fatalf("expected real memberCount, got %d", res.Details.MemberCount)
	}
	t.Logf("r/%s: %d members, %d active", res.Details.Subreddit, res.Details.MemberCount, res.Details.ActiveCount)
}

func TestPostThread_TreeFlattening(t *testing.T) {
	raw := loadFixture(t, "07_post_tree.json")
	srv, _, _ := newFixtureServer(t, []int{200}, [][]byte{raw})
	c := newTestClient(t, srv.URL)

	res, err := c.PostThread(context.Background(), PostThreadParams{URL: "https://www.reddit.com/r/smallbusiness/comments/1abc999/", Depth: 4, Pages: 1})
	if err != nil {
		t.Fatalf("PostThread: %v", err)
	}
	// Fixture tree: 2 top-level comments, one with a nested child => 3 total.
	if len(res.Thread.Comments) != 3 {
		t.Fatalf("expected 3 flattened comments, got %d", len(res.Thread.Comments))
	}
	depths := map[string]int{}
	for _, cm := range res.Thread.Comments {
		depths[cm.ID] = cm.Depth
		if cm.Subreddit != "smallbusiness" {
			// Tree comments carry no subreddit; they must inherit the post's (INV).
			t.Fatalf("tree comment %s inherited subreddit %q, want smallbusiness", cm.ID, cm.Subreddit)
		}
	}
	if depths["a1s2d3"] != 1 {
		t.Fatalf("nested comment depth = %d, want 1", depths["a1s2d3"])
	}
	if res.Thread.Post.ID != "1abc999" || res.Thread.Post.Subreddit != "smallbusiness" {
		t.Fatal("post header fields not mapped")
	}
}

// AC-2 / INV-2: blocked:true in a 200 is a result, not an error.
func TestBlocked_IsResultNotError(t *testing.T) {
	blockedBody := []byte(`{"blocked":true,"blockReason":"ip_rate_limited","blockedBodyText":"whoa there","itemCount":0,"items":[],"scrapedAt":"2026-09-15T00:00:00Z"}`)
	srv, _, _ := newFixtureServer(t, []int{200}, [][]byte{blockedBody})
	c := newTestClient(t, srv.URL)

	res, err := c.SearchComments(context.Background(), SearchCommentsParams{Query: "x"})
	if err != nil {
		t.Fatalf("blocked response must not be a Go error: %v", err)
	}
	if !res.Blocked || res.BlockReason != "ip_rate_limited" {
		t.Fatalf("expected Blocked with reason, got %+v", res.blockedInfo)
	}
	if res.Comments != nil && len(res.Comments) != 0 {
		t.Fatal("blocked result must carry no comments")
	}
}

// AC-3 / INV-3: 401 maps to ErrUnauthorized and is never retried.
func TestUnauthorized_FailsFast_NoRetry(t *testing.T) {
	var calls atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":"invalid token"}`))
	}))
	t.Cleanup(srv.Close)
	c := newTestClient(t, srv.URL)

	_, err := c.SearchComments(context.Background(), SearchCommentsParams{Query: "x"})
	if !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("expected ErrUnauthorized, got %v", err)
	}
	if n := calls.Load(); n != 1 {
		t.Fatalf("401 must not retry, got %d attempts", n)
	}
}

// 5xx retries with backoff, then succeeds (PRD §8: 2 attempts).
func TestServerError_RetriesThenSucceeds(t *testing.T) {
	var calls atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) == 1 {
			w.WriteHeader(http.StatusBadGateway)
			_, _ = w.Write([]byte(`bad gateway`))
			return
		}
		raw := loadFixture(t, "04_search_posts.json")
		_, _ = w.Write(raw)
	}))
	t.Cleanup(srv.Close)
	c := newTestClient(t, srv.URL)

	res, err := c.Search(context.Background(), SearchPostsParams{Query: "x", Limit: 10, Pages: 1})
	if err != nil {
		t.Fatalf("expected success after retry, got %v", err)
	}
	if len(res.Posts) == 0 {
		t.Fatal("retry did not return posts")
	}
	if n := calls.Load(); n != 2 {
		t.Fatalf("expected exactly 2 attempts (1 retry), got %d", n)
	}
}

// 5xx exhausted: the error is returned after MaxRetry attempts.
func TestServerError_ExhaustsRetries(t *testing.T) {
	var calls atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte(`boom`))
	}))
	t.Cleanup(srv.Close)
	c := newTestClient(t, srv.URL)

	_, err := c.SearchComments(context.Background(), SearchCommentsParams{Query: "x"})
	var apiErr *APIError
	if !errors.As(err, &apiErr) || apiErr.StatusCode != http.StatusInternalServerError {
		t.Fatalf("expected APIError 500, got %v", err)
	}
	if n := calls.Load(); n != 2 {
		t.Fatalf("expected 2 total attempts, got %d", n)
	}
}

// INV-1: every result is a domain type; this test pins the Source contract.
func TestSource_InterfaceContract(t *testing.T) {
	var _ Source = (*FetchLayerClient)(nil)
}

// The zero-item and blocked fixtures must stay small: they are committed
// regression guards, not data dumps.
func TestFixtures_StaySmall(t *testing.T) {
	for _, name := range []string{"01_search_communities.json", "02_search_comments_primary.json", "04_search_posts.json", "05_community_details.json", "07_post_tree.json"} {
		info, err := os.Stat("testdata/" + name)
		if err != nil {
			t.Fatalf("missing fixture %s: %v", name, err)
		}
		if info.Size() > 512*1024 {
			t.Fatalf("fixture %s is %d bytes; keep fixtures under 512KB", name, info.Size())
		}
	}
}

// Guard: the big comments fixture must parse as a valid envelope even though
// we do not commit asserts on its contents (they change with live data).
func TestBigFixture_ParsesAndMaps(t *testing.T) {
	raw := loadFixture(t, "03_search_comments_alternative.json")
	var wire wireSearchCommentsResp
	if err := json.Unmarshal(raw, &wire); err != nil {
		t.Fatalf("fixture does not match wire schema: %v", err)
	}
	comments := make([]Comment, 0, len(wire.Items))
	for _, w := range wire.Items {
		comments = append(comments, mapSearchComment(w))
	}
	if len(comments) == 0 {
		t.Fatal("fixture has items but mapping produced none")
	}
}
