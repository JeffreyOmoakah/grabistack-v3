// Command spike is Grabistack's Phase 0 runner (PRD §9): it hand-runs the
// five core FetchLayer endpoints against one real idea and saves every raw
// response as a JSON fixture. Those fixtures drive the zero-network client
// tests, so CI exercises the real wire shapes.
//
// Usage:
//
//	FETCHLAYER_API_KEY=ss-... go run ./cmd/spike -idea "AI bookkeeping for Nigerian SMEs"
//
// Five calls ≈ $0.01 of PAYG credits, inside the 30-call free tier.
// The spike deliberately does NOT use the internal/reddit client: it saves
// raw bodies verbatim, including blocked responses (those are valuable
// fixtures too). Fixture fidelity is proven later by httptest tests that
// serve these files through the real client.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

type call struct {
	name string
	path string
	body map[string]any
}

func main() {
	idea := flag.String("idea", "AI bookkeeping for Nigerian SMEs", "SaaS idea to test")
	out := flag.String("out", "internal/reddit/testdata", "fixture output directory")
	flag.Parse()

	key := os.Getenv("FETCHLAYER_API_KEY")
	if key == "" {
		fatal("FETCHLAYER_API_KEY is required")
	}
	base := strings.TrimRight(os.Getenv("FETCHLAYER_BASE_URL"), "/")
	if base == "" {
		base = "https://api.fetchlayer.dev/reddit"
	}
	if err := os.MkdirAll(*out, 0o755); err != nil {
		fatal("create out dir: %v", err)
	}

	communitiesQuery := *idea
	calls := []call{
		{
			name: "01_search_communities",
			path: "/search-communities",
			body: map[string]any{"query": communitiesQuery, "limit": 25, "pages": 1},
		},
		{
			name: "02_search_comments_primary",
			path: "/search-comments",
			body: map[string]any{"query": *idea, "sort": "relevance", "time": "year", "limit": 100, "pages": 3},
		},
		{
			name: "03_search_comments_alternative",
			path: "/search-comments",
			// Broad keyword terms beat literal-idea phrasing: the primary query
			// with the exact idea text often returns 0 items. Phase 2's LLM
			// query expansion exists precisely to produce queries like these.
			body: map[string]any{"query": "bookkeeping", "sort": "relevance", "time": "all", "limit": 100, "pages": 3},
		},
		{
			name: "04_search_posts",
			path: "/search",
			body: map[string]any{"query": *idea, "sort": "relevance", "time": "year", "limit": 50, "pages": 2},
		},
		// /community-details is appended below from the top resolved community.
	}

	client := &http.Client{Timeout: 60 * time.Second}

	var topSubreddit string
	var saved []string

	// Walk by index (not range): the community-details call is appended
	// after /search-communities resolves, and range would freeze len(calls).
	for i := 0; i < len(calls); i++ {
		c := calls[i]
		fmt.Printf("[%d] POST %s ... ", i+1, c.path)
		raw, status, err := doPost(client, base+c.path, key, c.body)
		if err != nil {
			fmt.Println("FAILED")
			fmt.Fprintf(os.Stderr, "  error: %v\n", err)
			fmt.Fprintln(os.Stderr, "  continuing — a single failed call must not kill the spike")
			continue
		}

		// Parse just enough to summarize and react to blocked.
		var probe struct {
			Blocked     bool    `json:"blocked"`
			BlockReason *string `json:"blockReason"`
			ItemCount   int     `json:"itemCount"`
			MemberCount *int    `json:"memberCount"`
			Items       []struct {
				Subreddit  *string `json:"subreddit"`
				Author     *string `json:"author"`
				Score      *int    `json:"score"`
				BodyText   *string `json:"bodyText"`
				Title      *string `json:"title"`
				CommentCnt *int    `json:"commentCount"`
			} `json:"items"`
		}
		_ = json.Unmarshal(raw, &probe)

		path := filepath.Join(*out, c.name+".json")
		if err := os.WriteFile(path, raw, 0o644); err != nil {
			fatal("write %s: %v", path, err)
		}
		saved = append(saved, path)

		switch {
		case probe.Blocked:
			reason := ""
			if probe.BlockReason != nil {
				reason = *probe.BlockReason
			}
			fmt.Printf("200 BLOCKED (%s) — saved as fixture\n", reason)
		case c.path == "/community-details":
			fmt.Printf("%d OK — saved %s\n", status, path)
		default:
			fmt.Printf("%d OK — %d items — saved %s\n", status, probe.ItemCount, path)
		}

		// Capture the first real subreddit for the community-details call,
		// and print sample evidence for the quality verdict.
		if c.path == "/search-communities" && len(probe.Items) > 0 && probe.Items[0].Subreddit != nil {
			topSubreddit = *probe.Items[0].Subreddit
			fmt.Println("  communities:", joinNames(probe.Items, 8))
		}
		if c.path == "/search-comments" {
			printCommentSamples(probe.Items)
		}
		if c.path == "/search" {
			fmt.Printf("  top posts: %s\n", joinTitles(probe.Items, 5))
		}

		// After the community search resolves, append the details call.
		if c.path == "/search-communities" && topSubreddit != "" {
			calls = append(calls, call{
				name: "05_community_details",
				path: "/community-details",
				body: map[string]any{"subreddit": topSubreddit},
			})
		}
	}

	fmt.Printf("\nSpike complete: %d fixtures in %s\n", len(saved), *out)
	if len(saved) < 4 {
		fmt.Fprintln(os.Stderr, "WARNING: fewer than 4 fixtures captured — evidence-quality gate (PRD §9 Phase 0) needs review before Phase 1 proceeds")
		os.Exit(1)
	}
}

func doPost(client *http.Client, url, key string, body map[string]any) ([]byte, int, error) {
	payload, err := json.Marshal(body)
	if err != nil {
		return nil, 0, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, strings.NewReader(string(payload)))
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("Authorization", "Bearer "+key)
	req.Header.Set("Content-Type", "application/json")

	resp, err := client.Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
	if err != nil {
		return nil, resp.StatusCode, err
	}
	return raw, resp.StatusCode, nil
}

func joinNames(items []struct {
	Subreddit  *string `json:"subreddit"`
	Author     *string `json:"author"`
	Score      *int    `json:"score"`
	BodyText   *string `json:"bodyText"`
	Title      *string `json:"title"`
	CommentCnt *int    `json:"commentCount"`
}, n int) string {
	var names []string
	for i, it := range items {
		if i >= n {
			break
		}
		if it.Subreddit != nil {
			names = append(names, "r/"+*it.Subreddit)
		}
	}
	return strings.Join(names, ", ")
}

func joinTitles(items []struct {
	Subreddit  *string `json:"subreddit"`
	Author     *string `json:"author"`
	Score      *int    `json:"score"`
	BodyText   *string `json:"bodyText"`
	Title      *string `json:"title"`
	CommentCnt *int    `json:"commentCount"`
}, n int) string {
	var out []string
	for i, it := range items {
		if i >= n {
			break
		}
		if it.Title != nil {
			out = append(out, clip(*it.Title, 60))
		}
	}
	return strings.Join(out, " | ")
}

func printCommentSamples(items []struct {
	Subreddit  *string `json:"subreddit"`
	Author     *string `json:"author"`
	Score      *int    `json:"score"`
	BodyText   *string `json:"bodyText"`
	Title      *string `json:"title"`
	CommentCnt *int    `json:"commentCount"`
}) {
	shown := 0
	for _, it := range items {
		if shown >= 3 {
			break
		}
		if it.BodyText == nil || it.Subreddit == nil {
			continue
		}
		shown++
		fmt.Printf("  r/%s (%d): %q\n", *it.Subreddit, ptrIntOr(it.Score, 0), clip(*it.BodyText, 140))
	}
}

func ptrIntOr(p *int, def int) int {
	if p == nil {
		return def
	}
	return *p
}

func clip(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ") // collapse whitespace
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}

func fatal(format string, args ...any) {
	fmt.Fprintf(os.Stderr, "spike: "+format+"\n", args...)
	os.Exit(1)
}
