// Command e2e runs one real validation end-to-end: Postgres -> FetchLayer ->
// LLM -> stored summary. It prints fetch-call counts (by endpoint, split
// cached/blocked) and LLM token totals — the honest cost line the PRD v3.1
// requires from every measured run.
//
// Usage: DATABASE_URL=... FETCHLAYER_API_KEY=... LLM_* go run ./cmd/e2e "idea text"
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"time"

	"github.com/JeffreyOmoakah/grabistack-v3/internal/reddit"
	"github.com/JeffreyOmoakah/grabistack-v3/internal/validations"
	"github.com/JeffreyOmoakah/grabistack-v3/pkg/llm"
)

// llmClient is the interface e2e counts through — matches validations.LLM.
type llmClient interface {
	CompleteJSON(ctx context.Context, system, user string, maxTokens int) (json.RawMessage, llm.Usage, error)
}

// countingSource wraps the real Source and tallies calls per endpoint for
// the cost report (TrackedSource wraps this, so usage rows still land).
type countingSource struct {
	inner reddit.Source
	calls map[string]int
}

func (c *countingSource) Search(ctx context.Context, p reddit.SearchPostsParams) (reddit.SearchPostsResult, error) {
	c.calls["/search"]++
	return c.inner.Search(ctx, p)
}
func (c *countingSource) SearchComments(ctx context.Context, p reddit.SearchCommentsParams) (reddit.SearchCommentsResult, error) {
	c.calls["/search-comments"]++
	return c.inner.SearchComments(ctx, p)
}
func (c *countingSource) SearchCommunities(ctx context.Context, p reddit.SearchCommunitiesParams) (reddit.SearchCommunitiesResult, error) {
	c.calls["/search-communities"]++
	return c.inner.SearchCommunities(ctx, p)
}
func (c *countingSource) CommunityDetails(ctx context.Context, p reddit.CommunityDetailsParams) (reddit.CommunityDetailsResult, error) {
	c.calls["/community-details"]++
	return c.inner.CommunityDetails(ctx, p)
}
func (c *countingSource) PostThread(ctx context.Context, p reddit.PostThreadParams) (reddit.PostThreadResult, error) {
	c.calls["/post"]++
	return c.inner.PostThread(ctx, p)
} // countingLLM wraps the client and accumulates token usage.
type countingLLM struct {
	inner      llmClient
	prompt     int
	completion int
	calls      int
}

func (c *countingLLM) CompleteJSON(ctx context.Context, system, user string, maxTokens int) (json.RawMessage, llm.Usage, error) {
	c.calls++
	raw, u, err := c.inner.CompleteJSON(ctx, system, user, maxTokens)
	c.prompt += u.PromptTokens
	c.completion += u.CompletionTokens
	return raw, u, err
}

func main() {
	start := time.Now()

	if len(os.Args) < 2 {
		fmt.Fprintln(os.Stderr, "usage: e2e \"idea text\"")
		os.Exit(2)
	}
	idea := os.Args[1]

	databaseURL := os.Getenv("DATABASE_URL")
	if databaseURL == "" {
		fmt.Fprintln(os.Stderr, "e2e: DATABASE_URL required (docker compose up -d db)")
		os.Exit(2)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()

	// Store + DB-backed cache/usage.
	pool, err := validations.NewPool(ctx, databaseURL)
	if err != nil {
		fmt.Fprintln(os.Stderr, "e2e: postgres:", err)
		os.Exit(1)
	}
	defer pool.Close()
	store := validations.NewStore(pool)
	dbStore := validations.NewDBStore(pool)

	// FetchLayer + decorators (LoadConfig applies the default base URL).
	flCfg, err := reddit.LoadConfig()
	if err != nil {
		fmt.Fprintln(os.Stderr, "e2e: fetchlayer config:", err)
		os.Exit(1)
	}
	counter := &countingSource{calls: map[string]int{}}
	fl := reddit.NewFetchLayerClient(flCfg)
	counter.inner = fl

	// LLM + token counter.
	llmCfg, err := llm.LoadConfig()
	if err != nil {
		fmt.Fprintln(os.Stderr, "e2e: llm config:", err)
		os.Exit(1)
	}
	llmCounter := &countingLLM{inner: llm.New(llmCfg)}

	svc := validations.NewService(store, counter, dbStore, dbStore, llmCounter)

	// Create the user + row like the API would, then run synchronously.
	user, err := store.UpsertUser(ctx, "e2e-local-user", "e2e@example.com")
	if err != nil {
		fmt.Fprintln(os.Stderr, "e2e: upsert user:", err)
		os.Exit(1)
	}
	row, err := store.CreateValidation(ctx, user.ID, idea, "", "deep")
	if err != nil {
		fmt.Fprintln(os.Stderr, "e2e: create validation:", err)
		os.Exit(1)
	}
	if err := svc.Run(ctx, row.ID, idea, "", "deep"); err != nil {
		fmt.Fprintf(os.Stderr, "e2e: run failed: %v\n", err)
		os.Exit(1)
	}

	// Report.
	final, err := store.GetValidation(ctx, row.ID, user.ID)
	if err != nil {
		fmt.Fprintln(os.Stderr, "e2e: read final row:", err)
		os.Exit(1)
	}

	fmt.Println("== e2e validation ==")
	fmt.Println("id:        ", row.ID)
	fmt.Println("status:    ", final.Status)
	fmt.Println("duration:  ", time.Since(start).Round(time.Second))
	fmt.Println("fetch calls:", counter.calls, "total")
	cached, blocked, err := dbStore.Tallies(ctx, row.ID)
	if err != nil {
		fmt.Fprintln(os.Stderr, "e2e: usage tallies:", err)
		cached, blocked = -1, -1
	}
	fmt.Printf("  cached=%d blocked=%d (billed = non-cached, non-blocked per PRD v3.1)\n", cached, blocked)
	fmt.Printf("llm:       %d calls, %d prompt + %d completion tokens\n", llmCounter.calls, llmCounter.prompt, llmCounter.completion)
	fmt.Println("== summary ==")
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	if len(final.Summary) > 0 {
		_ = enc.Encode(json.RawMessage(final.Summary))
	} else {
		fmt.Println("(no summary stored — status:", final.Status, ", error:", final.Error.String, ")")
	}
}
