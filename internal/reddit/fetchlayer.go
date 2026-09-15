package reddit

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// ErrUnauthorized means the FetchLayer key is invalid, revoked, or out of
// credits (PRD §8: fail fast, alert, do not retry — distinct from
// user-facing errors).
var ErrUnauthorized = errors.New("reddit: unauthorized (401) — key invalid, revoked, or out of credits")

// FetchLayerClient is the one Source implementation (PRD §5). Every
// FetchLayer endpoint is a POST with a JSON body and Bearer auth.
type FetchLayerClient struct {
	cfg    Config
	http   *http.Client
	retry  int
	nowNow func() time.Time // injectable clock for deterministic tests
}

// NewFetchLayerClient builds a client from cfg.
func NewFetchLayerClient(cfg Config) *FetchLayerClient {
	if cfg.BaseURL == "" {
		cfg.BaseURL = "https://api.fetchlayer.dev/reddit" // same default as LoadConfig
	}
	if cfg.Timeout == 0 {
		cfg.Timeout = 30 * time.Second
	}
	return &FetchLayerClient{
		cfg:    cfg,
		http:   &http.Client{Timeout: cfg.Timeout},
		retry:  cfg.MaxRetry,
		nowNow: time.Now,
	}
}

// ---- Wire DTOs (camelCase, from the FetchLayer OpenAPI spec) ----

type wireEnvelope struct {
	Blocked         bool     `json:"blocked"`
	BlockReason     *string  `json:"blockReason"`
	BlockedBodyText *string  `json:"blockedBodyText"`
	ScrapedAt       string   `json:"scrapedAt"`
	Transport       string   `json:"transport"`
	ResponseStatus  *float64 `json:"responseStatus"`
	PagesRequested  int      `json:"pagesRequested"`
	PagesScraped    int      `json:"pagesScraped"`
	ItemCount       int      `json:"itemCount"`
}

func (w wireEnvelope) blockInfo() blockedInfo {
	bi := blockedInfo{Blocked: w.Blocked}
	if w.BlockReason != nil {
		bi.BlockReason = *w.BlockReason
	}
	return bi
}

func (w wireEnvelope) scrapedAt() time.Time {
	if t, err := time.Parse(time.RFC3339, w.ScrapedAt); err == nil {
		return t
	}
	return time.Time{}
}

type wirePost struct {
	ID           *string  `json:"id"`
	Fullname     *string  `json:"fullname"`
	Subreddit    *string  `json:"subreddit"`
	SubredditPfx *string  `json:"subredditPrefixed"`
	Author       *string  `json:"author"`
	Title        *string  `json:"title"`
	Permalink    *string  `json:"permalink"`
	Shortlink    *string  `json:"shortlink"`
	URL          *string  `json:"url"`
	CreatedAt    *string  `json:"createdAt"`
	Flair        *string  `json:"flair"`
	Score        *float64 `json:"score"`
	CommentCount *float64 `json:"commentCount"`
	PreviewText  *string  `json:"previewText"`
	NSFW         bool     `json:"nsfw"`
}

type wireComment struct {
	ID               *string       `json:"id"`
	Fullname         *string       `json:"fullname"`
	Subreddit        *string       `json:"subreddit"`
	Author           *string       `json:"author"`
	ParentPostTitle  *string       `json:"parentPostTitle"`
	ParentPostAuthor *string       `json:"parentPostAuthor"`
	ParentPostURL    *string       `json:"parentPostUrl"`
	Permalink        *string       `json:"permalink"`
	CreatedAt        *string       `json:"createdAt"`
	Score            *float64      `json:"score"`
	ReplyCount       *float64      `json:"replyCount"`
	BodyText         string        `json:"bodyText"`
	Depth            *float64      `json:"depth"`
	Children         []wireComment `json:"children"`
}

type wireCommunity struct {
	Subreddit       *string `json:"subreddit"`
	Title           *string `json:"title"`
	DescriptionText *string `json:"descriptionText"`
	NSFW            bool    `json:"nsfw"`
	URL             *string `json:"url"`
}

// /search
type wireSearchResp struct {
	wireEnvelope
	Items []wirePost `json:"items"`
}

// /search-comments
type wireSearchCommentsResp struct {
	wireEnvelope
	Items []wireComment `json:"items"`
}

// /search-communities
type wireSearchCommunitiesResp struct {
	wireEnvelope
	Items []wireCommunity `json:"items"`
}

// /community-details (flat — no items array)
type wireCommunityDetailsResp struct {
	Blocked         bool     `json:"blocked"`
	BlockReason     *string  `json:"blockReason"`
	Subreddit       *string  `json:"subreddit"`
	Title           *string  `json:"title"`
	DescriptionText *string  `json:"descriptionText"`
	NSFW            bool     `json:"nsfw"`
	MemberCount     *float64 `json:"memberCount"`
	ActiveCount     *float64 `json:"activeCount"`
	CreatedAt       *string  `json:"createdAt"`
	ScrapedAt       string   `json:"scrapedAt"`
}

// /post
type wirePostResp struct {
	Blocked             bool          `json:"blocked"`
	BlockReason         *string       `json:"blockReason"`
	ID                  *string       `json:"id"`
	Fullname            *string       `json:"fullname"`
	Subreddit           *string       `json:"subreddit"`
	Author              *string       `json:"author"`
	Title               *string       `json:"title"`
	Permalink           *string       `json:"permalink"`
	BodyText            *string       `json:"bodyText"`
	CreatedAt           *string       `json:"createdAt"`
	Flair               *string       `json:"flair"`
	Score               *float64      `json:"score"`
	CommentCount        *float64      `json:"commentCount"`
	NSFW                bool          `json:"nsfw"`
	Comments            []wireComment `json:"comments"`
	CommentPagesScraped *float64      `json:"commentPagesScraped"`
	ScrapedAt           string        `json:"scrapedAt"`
}

// ---- Mapping helpers (nil-safe: spec fields are mostly nullable) ----

func s(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

func f(p *float64) int64 {
	if p == nil {
		return 0
	}
	return int64(*p)
}

func parseTime(p *string) *time.Time {
	if p == nil {
		return nil
	}
	if t, err := time.Parse(time.RFC3339, *p); err == nil {
		return &t
	}
	return nil
}

func mapPost(w wirePost) Post {
	return Post{
		ID:           s(w.ID),
		Fullname:     s(w.Fullname),
		Subreddit:    s(w.Subreddit),
		Author:       s(w.Author),
		Title:        s(w.Title),
		Permalink:    s(w.Permalink),
		URL:          s(w.URL),
		CreatedAtUTC: parseTime(w.CreatedAt),
		Flair:        s(w.Flair),
		Score:        f(w.Score),
		CommentCount: f(w.CommentCount),
		PreviewText:  s(w.PreviewText),
		NSFW:         w.NSFW,
	}
}

// mapTreeComment flattens one /post tree comment and its children, forcing
// the post's subreddit onto every node (tree comments carry no subreddit).
func mapTreeComment(w wireComment, subreddit string, depth int, out *[]Comment) {
	c := Comment{
		ID:           s(w.ID),
		Fullname:     s(w.Fullname),
		Subreddit:    subreddit,
		Author:       s(w.Author),
		Permalink:    s(w.Permalink),
		Body:         w.BodyText,
		Score:        f(w.Score),
		ReplyCount:   int64(len(w.Children)),
		Depth:        depth,
		CreatedAtUTC: parseTime(w.CreatedAt),
	}
	*out = append(*out, c)
	for _, child := range w.Children {
		mapTreeComment(child, subreddit, depth+1, out)
	}
}

func mapSearchComment(w wireComment) Comment {
	return Comment{
		ID:               s(w.ID),
		Fullname:         s(w.Fullname),
		Subreddit:        s(w.Subreddit),
		Author:           s(w.Author),
		ParentPostTitle:  s(w.ParentPostTitle),
		ParentPostAuthor: s(w.ParentPostAuthor),
		ParentPostURL:    s(w.ParentPostURL),
		Permalink:        s(w.Permalink),
		Body:             w.BodyText,
		Score:            f(w.Score),
		ReplyCount:       f(w.ReplyCount),
		CreatedAtUTC:     parseTime(w.CreatedAt),
	}
}

func mapCommunity(w wireCommunity) Community {
	return Community{
		Subreddit:       s(w.Subreddit),
		Title:           s(w.Title),
		DescriptionText: s(w.DescriptionText),
		NSFW:            w.NSFW,
		URL:             s(w.URL),
	}
}

// ---- Transport ----

// postJSON issues one POST and decodes the response into out. It applies
// the retry policy: 401 → ErrUnauthorized immediately; other 4xx → error
// without retry; 5xx / timeout → retried up to cfg.MaxRetry with backoff.
func (c *FetchLayerClient) postJSON(ctx context.Context, endpoint string, body any, out any) error {
	jsonBody, err := json.Marshal(body)
	if err != nil {
		return fmt.Errorf("reddit: marshal request: %w", err)
	}

	var lastErr error
	for attempt := 0; attempt < c.retry; attempt++ {
		if attempt > 0 {
			// Exponential backoff: 500ms, 1s, ... (PRD §8: 2 attempts).
			delay := time.Duration(1<<uint(attempt-1)) * 500 * time.Millisecond
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(delay):
			}
		}

		err := c.doOnce(ctx, endpoint, jsonBody, out)
		if err == nil {
			return nil
		}
		lastErr = err

		var apiErr *APIError
		switch {
		case errors.Is(err, ErrUnauthorized):
			return err // never retry a dead key (INV-3)
		case errors.As(err, &apiErr) && apiErr.StatusCode >= 400 && apiErr.StatusCode < 500:
			return err // client error — our bug, retrying won't help
		default:
			// 5xx, timeout, network — retryable; continue the loop
		}
	}
	return lastErr
}

func (c *FetchLayerClient) doOnce(ctx context.Context, endpoint string, jsonBody []byte, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost,
		strings.TrimRight(c.cfg.BaseURL, "/")+endpoint, bytes.NewReader(jsonBody))
	if err != nil {
		return fmt.Errorf("reddit: build request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+c.cfg.APIKey)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")

	resp, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("reddit: %s: %w", endpoint, err)
	}
	defer resp.Body.Close()

	raw, err := io.ReadAll(io.LimitReader(resp.Body, 32<<20)) // 32MB safety cap
	if err != nil {
		return fmt.Errorf("reddit: %s: read body: %w", endpoint, err)
	}

	if resp.StatusCode == http.StatusUnauthorized {
		return ErrUnauthorized
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return &APIError{
			Endpoint:   endpoint,
			StatusCode: resp.StatusCode,
			Body:       string(raw),
		}
	}

	if err := json.Unmarshal(raw, out); err != nil {
		return fmt.Errorf("reddit: %s: decode response: %w", endpoint, err)
	}
	return nil
}

// APIError is a non-2xx, non-401 response.
type APIError struct {
	Endpoint   string
	StatusCode int
	Body       string
}

func (e *APIError) Error() string {
	return fmt.Sprintf("reddit: %s: status %d: %s", e.Endpoint, e.StatusCode, truncate(e.Body, 200))
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "..."
}

// ---- Source implementation ----

func (c *FetchLayerClient) Search(ctx context.Context, p SearchPostsParams) (SearchPostsResult, error) {
	var wire wireSearchResp
	body := map[string]any{"query": p.Query, "limit": p.Limit, "pages": p.Pages}
	if p.Subreddit != "" {
		body["subreddit"] = p.Subreddit
	}
	if p.Sort != "" {
		body["sort"] = p.Sort
	}
	if p.Time != "" {
		body["time"] = p.Time
	}
	if err := c.postJSON(ctx, "/search", body, &wire); err != nil {
		return SearchPostsResult{}, err
	}
	posts := make([]Post, 0, len(wire.Items))
	for _, w := range wire.Items {
		posts = append(posts, mapPost(w))
	}
	return SearchPostsResult{
		Posts:        posts,
		blockedInfo:  wire.blockInfo(),
		PagesScraped: wire.PagesScraped,
		ScrapedAt:    wire.scrapedAt(),
	}, nil
}

func (c *FetchLayerClient) SearchComments(ctx context.Context, p SearchCommentsParams) (SearchCommentsResult, error) {
	var wire wireSearchCommentsResp
	body := map[string]any{"query": p.Query, "limit": p.Limit, "pages": p.Pages}
	if p.Subreddit != "" {
		body["subreddit"] = p.Subreddit
	}
	if p.Sort != "" {
		body["sort"] = p.Sort
	}
	if p.Time != "" {
		body["time"] = p.Time
	}
	if err := c.postJSON(ctx, "/search-comments", body, &wire); err != nil {
		return SearchCommentsResult{}, err
	}
	comments := make([]Comment, 0, len(wire.Items))
	for _, w := range wire.Items {
		comments = append(comments, mapSearchComment(w))
	}
	return SearchCommentsResult{
		Comments:     comments,
		blockedInfo:  wire.blockInfo(),
		PagesScraped: wire.PagesScraped,
		ScrapedAt:    wire.scrapedAt(),
	}, nil
}

func (c *FetchLayerClient) SearchCommunities(ctx context.Context, p SearchCommunitiesParams) (SearchCommunitiesResult, error) {
	var wire wireSearchCommunitiesResp
	body := map[string]any{"query": p.Query, "limit": p.Limit, "pages": p.Pages}
	if err := c.postJSON(ctx, "/search-communities", body, &wire); err != nil {
		return SearchCommunitiesResult{}, err
	}
	communities := make([]Community, 0, len(wire.Items))
	for _, w := range wire.Items {
		communities = append(communities, mapCommunity(w))
	}
	return SearchCommunitiesResult{
		Communities:  communities,
		blockedInfo:  wire.blockInfo(),
		PagesScraped: wire.PagesScraped,
		ScrapedAt:    wire.scrapedAt(),
	}, nil
}

func (c *FetchLayerClient) CommunityDetails(ctx context.Context, p CommunityDetailsParams) (CommunityDetailsResult, error) {
	var wire wireCommunityDetailsResp
	body := map[string]any{"subreddit": p.Subreddit}
	if err := c.postJSON(ctx, "/community-details", body, &wire); err != nil {
		return CommunityDetailsResult{}, err
	}
	if wire.Blocked {
		return CommunityDetailsResult{
			blockedInfo: blockedInfo{Blocked: true, BlockReason: s(wire.BlockReason)},
		}, nil
	}
	return CommunityDetailsResult{
		Details: CommunityDetails{
			Subreddit:       s(wire.Subreddit),
			MemberCount:     f(wire.MemberCount),
			ActiveCount:     f(wire.ActiveCount),
			Title:           s(wire.Title),
			DescriptionText: s(wire.DescriptionText),
			NSFW:            wire.NSFW,
			CreatedAt:       parseTime(wire.CreatedAt),
		},
		blockedInfo: blockedInfo{Blocked: false},
		ScrapedAt: func() time.Time {
			if t, err := time.Parse(time.RFC3339, wire.ScrapedAt); err == nil {
				return t
			}
			return time.Time{}
		}(),
	}, nil
}

func (c *FetchLayerClient) PostThread(ctx context.Context, p PostThreadParams) (PostThreadResult, error) {
	var wire wirePostResp
	body := map[string]any{"url": p.URL}
	if p.Depth > 0 {
		body["depth"] = p.Depth
	}
	if p.Pages > 0 {
		body["pages"] = p.Pages
	}
	if err := c.postJSON(ctx, "/post", body, &wire); err != nil {
		return PostThreadResult{}, err
	}
	if wire.Blocked {
		return PostThreadResult{
			blockedInfo: blockedInfo{Blocked: true, BlockReason: s(wire.BlockReason)},
		}, nil
	}
	post := Post{
		ID:           s(wire.ID),
		Fullname:     s(wire.Fullname),
		Subreddit:    s(wire.Subreddit),
		Author:       s(wire.Author),
		Title:        s(wire.Title),
		Permalink:    s(wire.Permalink),
		CreatedAtUTC: parseTime(wire.CreatedAt),
		Flair:        s(wire.Flair),
		Score:        f(wire.Score),
		CommentCount: f(wire.CommentCount),
		NSFW:         wire.NSFW,
	}
	var comments []Comment
	for _, w := range wire.Comments {
		mapTreeComment(w, post.Subreddit, 0, &comments)
	}
	return PostThreadResult{
		Thread: PostThread{
			Post:            post,
			BodyText:        s(wire.BodyText),
			Comments:        comments,
			CommentCount:    post.CommentCount,
			CommentsScraped: f(wire.CommentPagesScraped),
		},
		blockedInfo: blockedInfo{Blocked: false},
		ScrapedAt: func() time.Time {
			if t, err := time.Parse(time.RFC3339, wire.ScrapedAt); err == nil {
				return t
			}
			return time.Time{}
		}(),
	}, nil
}
