package validations

import (
	"context"
	"os"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
)

// Shared helpers for the integration-tagged Postgres tests
// (store_pg_test.go; run with -tags integration and DATABASE_URL set).

func envOrSkip(t *testing.T, key string) string {
	t.Helper()
	v := os.Getenv(key)
	if v == "" {
		t.Skipf("%s not set — skipping integration test", key)
	}
	return v
}

func cleanupUser(t *testing.T, pool *pgxpoolWrap, userID string) {
	t.Helper()
	t.Cleanup(func() {
		ctx := context.Background()
		// Validations reference users; comparisons reference validations.
		_, _ = pool.pool.Exec(ctx, "DELETE FROM validations WHERE user_id = $1", userID)
		_, _ = pool.pool.Exec(ctx, "DELETE FROM users WHERE id = $1", userID)
	})
}

// pgxpoolWrap gives cleanup access to the raw pool.
type pgxpoolWrap struct {
	pool *pgxpool.Pool
}
