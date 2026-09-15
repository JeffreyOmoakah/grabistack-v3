// Package reddit is Grabistack's domain layer for Reddit evidence.
//
// It is deliberately named after the domain, not the vendor (PRD §5): the
// Source interface is the seam a second data provider would implement, and
// nothing outside this package may reference FetchLayer types (INV-1).
package reddit

import "time"

// Community is a subreddit resolved from a query — real, not hallucinated.
type Community struct {
	Subreddit       string
	Title           string
	DescriptionText string
	NSFW            bool
	URL             string
}

// CommunityDetails is the niche-vs-dead signal for a subreddit.
// memberCount comes from /community-details only (not /search-communities).
type CommunityDetails struct {
	Subreddit       string
	MemberCount     int64
	ActiveCount     int64
	Title           string
	DescriptionText string
	NSFW            bool
	CreatedAt       *time.Time
}

// Post is a Reddit post (listing item).
type Post struct {
	ID           string // bare id, no t3_ prefix
	Fullname     string
	Subreddit    string
	Author       string
	Title        string
	Permalink    string // absolute URL
	URL          string
	CreatedAtUTC *time.Time
	Flair        string
	Score        int64
	CommentCount int64
	PreviewText  string
	NSFW         bool
}

// Comment is a Reddit comment — the unit of evidence in Grabistack.
// /search-comments returns no parent post ID, only parent-post denormals;
// post_id is therefore not part of the domain comment.
type Comment struct {
	ID               string // bare id, no t1_ prefix
	Fullname         string
	Subreddit        string
	Author           string
	ParentPostTitle  string
	ParentPostAuthor string
	ParentPostURL    string
	Permalink        string // absolute URL
	Body             string
	Score            int64
	ReplyCount       int64
	Depth            int // tree depth; 0 for search results
	CreatedAtUTC     *time.Time
}

// PostThread is a deep-dive on one post with its comment tree.
type PostThread struct {
	Post            Post
	BodyText        string
	Comments        []Comment
	CommentCount    int64
	CommentsScraped int64
}

// SearchPostsParams are the inputs for /search.
type SearchPostsParams struct {
	Query     string
	Subreddit string // optional
	Sort      string // relevance|new|comments|top
	Time      string // hour|day|week|month|year|all, optional
	Limit     int
	Pages     int
}

// SearchCommentsParams are the inputs for /search-comments.
type SearchCommentsParams struct {
	Query     string
	Subreddit string // optional
	Sort      string
	Time      string
	Limit     int
	Pages     int
}

// SearchCommunitiesParams are the inputs for /search-communities.
type SearchCommunitiesParams struct {
	Query string
	Limit int
	Pages int
}

// CommunityDetailsParams are the inputs for /community-details.
type CommunityDetailsParams struct {
	Subreddit string
}

// PostThreadParams are the inputs for /post.
type PostThreadParams struct {
	URL   string
	Depth int
	Pages int
}

// blockedInfo is embedded in every result: a 200 with blocked:true is a
// soft failure, not an error (INV-2, PRD §8).
type blockedInfo struct {
	Blocked     bool
	BlockReason string
}
