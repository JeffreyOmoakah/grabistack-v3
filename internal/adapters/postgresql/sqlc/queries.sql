-- Grabistack Phase 1 queries. The ownership rule from PRD v3.1 §5 is encoded
-- here: every per-validation query filters on user_id, so a foreign ID is
-- simply not found (404 at the API layer, never 403).

-- name: UpsertUser :one
-- Called by the auth middleware on every authenticated request.
INSERT INTO users (clerk_id, email)
VALUES ($1, $2)
ON CONFLICT (clerk_id) DO UPDATE
SET email = EXCLUDED.email,
    updated_at = NOW()
RETURNING *;

-- name: GetUserByClerkID :one
SELECT * FROM users WHERE clerk_id = $1 LIMIT 1;

-- name: CreateValidation :one
INSERT INTO validations (user_id, idea, context, depth)
VALUES ($1, $2, $3, $4)
RETURNING *;

-- name: GetValidation :one
-- Ownership: user_id in WHERE so foreign IDs return no rows (PRD v3.1 §5).
SELECT * FROM validations WHERE id = $1 AND user_id = $2 LIMIT 1;

-- name: GetValidationPublic :one
-- Public report lookup: no ownership filter (PRD v3.1 §5 — only /report is public).
SELECT * FROM validations WHERE id = $1 LIMIT 1;

-- name: ListValidationsByUser :many
-- Dashboard list, newest first; pagination via LIMIT/OFFSET (20 per page).
SELECT * FROM validations
WHERE user_id = $1
ORDER BY created_at DESC
LIMIT $2 OFFSET $3;

-- name: CountValidationsByUserToday :one
-- Free-tier daily quota check (1/day at the API layer).
SELECT COUNT(*) FROM validations
WHERE user_id = $1 AND created_at >= date_trunc('day', NOW());

-- name: CountValidationsByUser :one
-- Dashboard pagination total.
SELECT COUNT(*) FROM validations WHERE user_id = $1;

-- name: UpdateValidationStatus :exec
UPDATE validations
SET status = $2, step = $3, updated_at = NOW()
WHERE id = $1;

-- name: UpdateValidationProgress :exec
-- Worker writes step + JSONB documents as pipeline stages complete.
-- NULL params leave the existing column value untouched (COALESCE).
UPDATE validations
SET status = @status::text,
    step  = @step::text,
    queries = COALESCE(sqlc.narg('queries')::jsonb, queries),
    subreddits = COALESCE(sqlc.narg('subreddits')::jsonb, subreddits),
    result = COALESCE(sqlc.narg('result')::jsonb, result),
    summary = COALESCE(sqlc.narg('summary')::jsonb, summary),
    error = COALESCE(sqlc.narg('error')::text, error),
    updated_at = NOW()
WHERE id = @id::text;

-- ---- Fetch cache (PRD v3.1 section 5: cache hit = zero credits) ----

-- name: GetFetchCache :one
SELECT response, blocked, fetched_at
FROM fetch_cache
WHERE request_hash = $1::text AND expires_at > NOW();

-- name: PutFetchCache :exec
INSERT INTO fetch_cache (request_hash, endpoint, params, response, blocked, fetched_at, expires_at)
VALUES ($1, $2, $3, $4, $5, NOW(), $6)
ON CONFLICT (request_hash) DO UPDATE
SET response = EXCLUDED.response,
    blocked = EXCLUDED.blocked,
    fetched_at = NOW(),
    expires_at = EXCLUDED.expires_at;

-- ---- Usage accounting (budget + circuit breaker input) ----

-- name: InsertFetchUsage :exec
INSERT INTO fetch_usage (validation_id, endpoint, cached, blocked, status_code, latency_ms)
VALUES ($1, $2, $3, $4, $5, $6);

-- name: CountMonthlyBilledCalls :one
-- Circuit breaker input: non-cached (billed) calls this calendar month.
SELECT COUNT(*) FROM fetch_usage
WHERE cached = FALSE AND created_at >= date_trunc('month', NOW());

-- name: CountUsageByValidationCached :one
SELECT COUNT(*) FROM fetch_usage WHERE validation_id = $1 AND cached = TRUE;

-- name: CountUsageByValidationBlocked :one
SELECT COUNT(*) FROM fetch_usage WHERE validation_id = $1 AND blocked = TRUE;

-- ---- Phase 5: billing, re-validation, comparison ----

-- name: InsertWebhookEvent :exec
INSERT INTO webhook_events (id, provider) VALUES ($1, $2)
ON CONFLICT (id) DO NOTHING;

-- name: GetUserByID :one
SELECT * FROM users WHERE id = $1;

-- name: SetUserSubscription :exec
UPDATE users
SET subscription = $2,
    polar_customer_id = COALESCE(NULLIF($3::text, ''), polar_customer_id),
    updated_at = NOW()
WHERE id = $1;

-- name: CountValidationsByUserThisMonth :one
SELECT COUNT(*) FROM validations
WHERE user_id = $1 AND created_at >= date_trunc('month', NOW());

-- name: GetValidationWithUser :one
-- Join for tier resolution on re-validation ownership checks.
SELECT v.*, u.subscription AS user_subscription FROM validations v
JOIN users u ON u.id = v.user_id
WHERE v.id = $1;

-- name: ListCompletedByIDs :many
SELECT * FROM validations WHERE id = ANY($1::text[]) AND status = 'completed';

-- name: InsertComparison :one
INSERT INTO comparisons (user_id, validation_a_id, validation_b_id)
VALUES ($1, $2, $3)
RETURNING *;

-- name: FindUserByPolarCustomerID :one
SELECT * FROM users WHERE polar_customer_id = $1;

-- name: FindUserByEmail :one
SELECT * FROM users WHERE email = $1;

-- name: DeleteWebhookEvent :exec
DELETE FROM webhook_events WHERE id = $1;

-- name: UpdateValidationDelta :exec
UPDATE validations SET delta = $2, updated_at = NOW() WHERE id = $1;

-- name: SetParent :exec
UPDATE validations SET parent_id = $2, updated_at = NOW() WHERE id = $1;

-- name: CreateValidationDailyQuota :one
-- Atomic free-tier gate (audit H-2): the quota check is part of the INSERT,
-- so concurrent requests cannot all observe a below-cap count and mint rows.
-- No rows returned = cap reached (store maps pgx.ErrNoRows -> ErrQuotaExhausted).
INSERT INTO validations (user_id, idea, context, depth)
SELECT $1, $2, $3, $4
WHERE (SELECT COUNT(*) FROM validations
       WHERE user_id = $1 AND created_at >= date_trunc('day', NOW()))
      < $5::bigint
RETURNING *;

-- name: CreateValidationMonthlyQuota :one
-- Atomic monthly gate for paid tiers and re-validations (audit H-2).
INSERT INTO validations (user_id, idea, context, depth)
SELECT $1, $2, $3, $4
WHERE (SELECT COUNT(*) FROM validations
       WHERE user_id = $1 AND created_at >= date_trunc('month', NOW()))
      < $5::bigint
RETURNING *;

-- name: LockUserQuota :exec
-- Per-user advisory transaction lock (audit H-2). Must run in the SAME
-- transaction as the quota-gated INSERT: the lock serializes concurrent
-- creates for one user, and the INSERT's fresh snapshot then observes the
-- prior transaction's row. A plain INSERT..WHERE COUNT < limit is still
-- racy under READ COMMITTED (two txs can both count below the cap).
SELECT pg_advisory_xact_lock(hashtext($1));
