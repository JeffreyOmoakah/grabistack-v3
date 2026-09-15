-- +goose Up
-- FetchLayer-era evidence + cost tables (PRD v3.0 §5).
-- Shape rules encoded here, straight from the vendor spec and the spike:
--   * IDs are bare (no t3_/t1_ prefix); fullname carries the prefix.
--   * permalinks are absolute URLs.
--   * created_at_utc is ISO 8601 (TIMESTAMPTZ), not a Unix epoch.
--   * /search-comments returns NO parent post id — post_id is nullable.

CREATE TABLE reddit_posts (
    id             TEXT PRIMARY KEY,                  -- bare id, no t3_ prefix
    fullname       TEXT DEFAULT '',
    subreddit      TEXT NOT NULL,
    title          TEXT NOT NULL,
    body_text      TEXT DEFAULT '',                   -- was selftext
    score          INTEGER DEFAULT 0,
    comment_count  INTEGER DEFAULT 0,
    author         TEXT DEFAULT '',
    permalink      TEXT DEFAULT '',                   -- absolute URL
    flair          TEXT DEFAULT '',
    nsfw           BOOLEAN NOT NULL DEFAULT FALSE,
    created_at_utc TIMESTAMPTZ NOT NULL,
    cached_at      TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE reddit_comments (
    id                 TEXT PRIMARY KEY,              -- bare id, no t1_ prefix
    post_id            TEXT REFERENCES reddit_posts(id) ON DELETE SET NULL,
    -- NULLABLE: /search-comments returns no parent post id (PRD v3.0).
    parent_post_title  TEXT DEFAULT '',
    parent_post_author TEXT DEFAULT '',
    parent_post_url    TEXT DEFAULT '',
    subreddit          TEXT NOT NULL DEFAULT '',      -- denormalized; comment search gives it directly
    body_text          TEXT NOT NULL,
    score              INTEGER DEFAULT 0,
    reply_count        INTEGER DEFAULT 0,
    author             TEXT DEFAULT '',
    permalink          TEXT DEFAULT '',               -- absolute URL
    depth              INTEGER DEFAULT 0,             -- tree depth; 0 for search results
    created_at_utc     TIMESTAMPTZ NOT NULL,
    cached_at          TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE fetch_cache (
    request_hash  TEXT PRIMARY KEY,                  -- sha256(endpoint + canonical params)
    endpoint      TEXT NOT NULL,
    params        JSONB NOT NULL,
    response      JSONB NOT NULL,
    blocked       BOOLEAN NOT NULL DEFAULT FALSE,
    fetched_at    TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    expires_at    TIMESTAMPTZ NOT NULL
);

CREATE TABLE fetch_usage (
    id            BIGSERIAL PRIMARY KEY,
    validation_id TEXT REFERENCES validations(id) ON DELETE CASCADE,
    endpoint      TEXT NOT NULL,
    cached        BOOLEAN NOT NULL DEFAULT FALSE,
    blocked       BOOLEAN NOT NULL DEFAULT FALSE,
    status_code   INTEGER,
    latency_ms    INTEGER,
    created_at    TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

COMMENT ON COLUMN reddit_comments.post_id IS 'Nullable: /search-comments returns no parent post id';
COMMENT ON COLUMN reddit_posts.id IS 'Bare Reddit id, no t3_ prefix; fullname column carries the prefix';
COMMENT ON COLUMN fetch_cache.request_hash IS 'sha256(endpoint + canonical_json(params))';

CREATE INDEX idx_reddit_posts_subreddit  ON reddit_posts(subreddit);
CREATE INDEX idx_reddit_comments_post    ON reddit_comments(post_id);
CREATE INDEX idx_reddit_comments_sub     ON reddit_comments(subreddit);
CREATE INDEX idx_fetch_cache_expires     ON fetch_cache(expires_at);
CREATE INDEX idx_fetch_usage_validation  ON fetch_usage(validation_id);
CREATE INDEX idx_fetch_usage_created     ON fetch_usage(created_at);

-- +goose Down
DROP TABLE IF EXISTS fetch_usage;
DROP TABLE IF EXISTS fetch_cache;
DROP TABLE IF EXISTS reddit_comments;
DROP TABLE IF EXISTS reddit_posts;
