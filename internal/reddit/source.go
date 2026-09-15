package reddit

import (
	"context"
	"time"
)

// Source is the one seam between Grabistack and any Reddit data provider
// (PRD §5: one interface, one implementation, one file). A FetchLayer outage
// or price change must be a swap, not a rewrite.
//
// Implementations return domain types only (INV-1). A provider-level block
// (HTTP 200 with blocked:true) is carried on the result, not returned as an
// error (INV-2). Authentication failures surface as ErrUnauthorized (INV-3).
type Source interface {
	// Search posts by keyword, globally or within a subreddit.
	Search(ctx context.Context, p SearchPostsParams) (SearchPostsResult, error)
	// SearchComments is the primary evidence source: comment-level search.
	SearchComments(ctx context.Context, p SearchCommentsParams) (SearchCommentsResult, error)
	// SearchCommunities grounds the LLM's subreddit guesses in real ones.
	SearchCommunities(ctx context.Context, p SearchCommunitiesParams) (SearchCommunitiesResult, error)
	// CommunityDetails returns member/active counts for the niche verdict.
	CommunityDetails(ctx context.Context, p CommunityDetailsParams) (CommunityDetailsResult, error)
	// PostThread deep-dives one post: full body plus a depth-limited comment tree.
	PostThread(ctx context.Context, p PostThreadParams) (PostThreadResult, error)
}

// SearchPostsResult is a /search response mapped to the domain.
type SearchPostsResult struct {
	Posts []Post
	blockedInfo
	PagesScraped int
	ScrapedAt    time.Time
}

// SearchCommentsResult is a /search-comments response mapped to the domain.
type SearchCommentsResult struct {
	Comments []Comment
	blockedInfo
	PagesScraped int
	ScrapedAt    time.Time
}

// SearchCommunitiesResult is a /search-communities response mapped to the domain.
type SearchCommunitiesResult struct {
	Communities []Community
	blockedInfo
	PagesScraped int
	ScrapedAt    time.Time
}

// CommunityDetailsResult is a /community-details response mapped to the domain.
type CommunityDetailsResult struct {
	Details CommunityDetails
	blockedInfo
	ScrapedAt time.Time
}

// PostThreadResult is a /post response mapped to the domain.
type PostThreadResult struct {
	Thread PostThread
	blockedInfo
	ScrapedAt time.Time
}
