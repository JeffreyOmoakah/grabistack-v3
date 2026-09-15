-- +goose Up
-- Audit M-3: the billing webhook's email fallback matches the first users
-- row with an email. Without a uniqueness constraint, a duplicate row (any
-- path that ever wrote an unverified email) can absorb a victim's
-- subscription. Reassign duplicate users' validations to the oldest row
-- (FK-safe), then enforce uniqueness.

UPDATE validations v
SET user_id = older.id
FROM users u
JOIN users older
  ON older.email = u.email
 AND older.id <> u.id
 AND older.created_at < u.created_at
WHERE v.user_id = u.id;

DELETE FROM users u
WHERE EXISTS (
    SELECT 1 FROM users older
    WHERE older.email = u.email
      AND older.created_at < u.created_at
);

DROP INDEX IF EXISTS idx_users_email;

CREATE UNIQUE INDEX idx_users_email ON users(email);

-- +goose Down
DROP INDEX IF EXISTS idx_users_email;
-- Note: Down cannot restore pre-dedup rows or the old non-unique index name
-- meaningfully; the index drop alone restores write behavior.
