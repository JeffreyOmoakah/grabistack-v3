//go:build integration

// Concurrency proof for the atomic quota gates (audit H-2). Runs against a
// real Postgres (DATABASE_URL) and fires N parallel creates at a small cap:
// the check-then-act race would mint N rows; the atomic INSERT...WHERE gate
// must mint exactly the cap.
//
// Run: go test -tags integration ./internal/validations/ -run TestAtomicQuota -v
package validations

import (
	"context"
	"sync"
	"testing"

	"github.com/JeffreyOmoakah/grabistack-v3/internal/adapters/postgresql/sqlc"
)

func newIntegrationStore(t *testing.T) (*Store_, *pgxpoolWrap) {
	t.Helper()
	url := envOrSkip(t, "DATABASE_URL")
	ctx := context.Background()
	pool, err := NewPool(ctx, url)
	if err != nil {
		t.Fatalf("open pool: %v", err)
	}
	t.Cleanup(pool.Close)
	return NewStore(pool), &pgxpoolWrap{pool: pool}
}

func TestAtomicQuota_ConcurrentDailyCreate(t *testing.T) {
	store, wrap := newIntegrationStore(t)
	ctx := context.Background()

	const (
		concurrency = 16
		dailyLimit  = 3
	)
	clerkID := "test_h2_daily_" + t.Name()
	user, err := store.UpsertUser(ctx, clerkID, "h2-daily@example.com")
	if err != nil {
		t.Fatalf("upsert user: %v", err)
	}
	cleanupUser(t, wrap, user.ID)

	var wg sync.WaitGroup
	errs := make(chan error, concurrency)
	created := make(chan sqlc.Validation, concurrency)
	for i := 0; i < concurrency; i++ {
		wg.Add(1)
		go func(n int) {
			defer wg.Done()
			v, err := store.CreateValidationDailyQuota(ctx, user.ID, "idea", "", "shallow", dailyLimit)
			if err != nil {
				errs <- err
				return
			}
			created <- v
		}(i)
	}
	wg.Wait()
	close(errs)
	close(created)

	inserted := len(created)
	for err := range errs {
		if err != ErrQuotaExhausted {
			t.Fatalf("unexpected error from gate: %v", err)
		}
	}
	if inserted != dailyLimit {
		t.Fatalf("atomic gate allowed %d inserts, want exactly %d (audit H-2 violated)", inserted, dailyLimit)
	}
}

func TestAtomicQuota_ConcurrentMonthlyCreate(t *testing.T) {
	store, wrap := newIntegrationStore(t)
	ctx := context.Background()

	const (
		concurrency  = 12
		monthlyLimit = 2
	)
	clerkID := "test_h2_month_" + t.Name()
	user, err := store.UpsertUser(ctx, clerkID, "h2-month@example.com")
	if err != nil {
		t.Fatalf("upsert user: %v", err)
	}
	cleanupUser(t, wrap, user.ID)

	var wg sync.WaitGroup
	created := make(chan struct{}, concurrency)
	for i := 0; i < concurrency; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := store.CreateValidationMonthlyQuota(ctx, user.ID, "idea", "", "deep", monthlyLimit)
			if err == nil {
				created <- struct{}{}
			}
		}()
	}
	wg.Wait()
	close(created)

	if got := len(created); got != monthlyLimit {
		t.Fatalf("monthly gate allowed %d inserts, want exactly %d", got, monthlyLimit)
	}
}
