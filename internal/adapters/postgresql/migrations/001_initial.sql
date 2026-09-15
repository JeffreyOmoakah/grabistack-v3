-- +goose Up
-- Grabistack core app tables (PRD §5). Evidence tables live in 002.

CREATE TABLE users (
    id                TEXT PRIMARY KEY DEFAULT gen_random_uuid()::text,
    clerk_id          TEXT NOT NULL UNIQUE,
    email             TEXT NOT NULL,
    subscription      TEXT NOT NULL DEFAULT 'free',
    polar_customer_id TEXT,
    created_at        TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at        TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE validations (
    id            TEXT PRIMARY KEY DEFAULT gen_random_uuid()::text,
    user_id       TEXT NOT NULL REFERENCES users(id),
    parent_id     TEXT REFERENCES validations(id),
    idea          TEXT NOT NULL,
    context       TEXT DEFAULT '',
    status        TEXT NOT NULL DEFAULT 'pending',
    step          TEXT DEFAULT '',
    depth         TEXT NOT NULL DEFAULT 'shallow',   -- shallow | deep
    queries       JSONB DEFAULT '[]',
    subreddits    JSONB DEFAULT '[]',                -- resolved, post-/search-communities
    result        JSONB DEFAULT '{}',
    summary       JSONB DEFAULT '{}',
    delta         JSONB DEFAULT '{}',
    error         TEXT DEFAULT '',
    fetch_calls   INTEGER NOT NULL DEFAULT 0,        -- credits spent
    fetch_cached  INTEGER NOT NULL DEFAULT 0,        -- calls served from cache
    created_at    TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at    TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE comparisons (
    id              TEXT PRIMARY KEY DEFAULT gen_random_uuid()::text,
    user_id         TEXT NOT NULL REFERENCES users(id),
    validation_a_id TEXT NOT NULL REFERENCES validations(id),
    validation_b_id TEXT NOT NULL REFERENCES validations(id),
    created_at      TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE report_views (
    id            SERIAL PRIMARY KEY,
    validation_id TEXT NOT NULL REFERENCES validations(id),
    viewed_at     TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    referrer      TEXT DEFAULT ''
);

CREATE INDEX idx_users_clerk             ON users(clerk_id);
CREATE INDEX idx_validations_user        ON validations(user_id);
CREATE INDEX idx_validations_status      ON validations(status);
CREATE INDEX idx_validations_created     ON validations(created_at);
CREATE INDEX idx_validations_parent      ON validations(parent_id);
CREATE INDEX idx_comparisons_user        ON comparisons(user_id);
CREATE INDEX idx_report_views_validation ON report_views(validation_id);

-- +goose Down
DROP TABLE IF EXISTS report_views;
DROP TABLE IF EXISTS comparisons;
DROP TABLE IF EXISTS validations;
DROP TABLE IF EXISTS users;
