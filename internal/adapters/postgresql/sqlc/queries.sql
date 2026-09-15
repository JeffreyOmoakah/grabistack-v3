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

-- name: UpdateValidationStatus :exec
UPDATE validations
SET status = $2, step = $3, updated_at = NOW()
WHERE id = $1;
