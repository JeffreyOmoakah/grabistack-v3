package validations

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/JeffreyOmoakah/grabistack-v3/internal/adapters/postgresql/sqlc"
	"github.com/JeffreyOmoakah/grabistack-v3/internal/billing"
	"github.com/JeffreyOmoakah/grabistack-v3/internal/reddit"
)

// ErrNotFound is returned when a validation does not exist for its owner
// (PRD v3.1 §5: foreign IDs 404, never 403 — the handler maps this directly).
var ErrNotFound = errors.New("validations: not found")

// ErrQuotaExhausted is returned by the atomic quota-gated create when the
// tier cap is already reached (audit H-2: the check is part of the INSERT,
// so concurrent requests cannot race past the limit).
var ErrQuotaExhausted = errors.New("validations: quota exhausted")

// Store is the persistence surface the pipeline and handlers use.
type Store interface {
	CreateValidation(ctx context.Context, userID, idea, ideaContext, depth string) (sqlc.Validation, error)
	// Quota-gated creates (audit H-2): insert only if the user's day/month
	// count is below the limit, atomically. ErrQuotaExhausted when at cap.
	CreateValidationDailyQuota(ctx context.Context, userID, idea, ideaContext, depth string, dailyLimit int64) (sqlc.Validation, error)
	CreateValidationMonthlyQuota(ctx context.Context, userID, idea, ideaContext, depth string, monthlyLimit int64) (sqlc.Validation, error)
	GetValidation(ctx context.Context, id, userID string) (sqlc.Validation, error)
	GetPublicValidation(ctx context.Context, id string) (sqlc.Validation, error) // report: no ownership filter
	ListByUser(ctx context.Context, userID string, limit, offset int32) ([]sqlc.Validation, error)
	CountByUserToday(ctx context.Context, userID string) (int64, error)
	UpdateStatus(ctx context.Context, id, status, step string) error
	UpdateProgress(ctx context.Context, id, status, step string, queries, subreddits, result, summary json.RawMessage, errMsg *string) error
	CountMonthlyBilledCalls(ctx context.Context) (int64, error)
	UpsertUser(ctx context.Context, clerkID, email string) (sqlc.User, error)
	GetUserByID(ctx context.Context, id string) (sqlc.User, error)
	SetUserSubscription(ctx context.Context, userID, subscription string, polarCustomerID *string) error
	RecordWebhookEvent(ctx context.Context, id, provider string) error
	CountByUserThisMonth(ctx context.Context, userID string) (int64, error)
	GetValidationWithUser(ctx context.Context, id string) (sqlc.GetValidationWithUserRow, error)
	ListCompletedByIDs(ctx context.Context, ids []string) ([]sqlc.Validation, error)
	UpdateValidationDelta(ctx context.Context, id string, delta json.RawMessage) error
	SetParent(ctx context.Context, childID, parentID string) error
	InsertComparison(ctx context.Context, userID, aID, bID string) (sqlc.Comparison, error)
}

// NewPool opens the application connection pool. The schema is migrated at
// server boot by goose; e2e assumes an already-migrated database.
func NewPool(ctx context.Context, databaseURL string) (*pgxpool.Pool, error) {
	return pgxpool.New(ctx, databaseURL)
}

// Store_ is the concrete sqlc-backed Store.
type Store_ struct {
	q    *sqlc.Queries
	pool *pgxpool.Pool // txs begin here (sqlc's pgx DBTX has no Begin)
}

// NewStore builds a Store over a pgx connection pool. The pgx/v5 sql_package
// DBTX is satisfied by *pgxpool.Pool (and pgx.Conn / pgx.Tx).
func NewStore(pool *pgxpool.Pool) *Store_ { return &Store_{q: sqlc.New(pool), pool: pool} }

// compile-time proof the pool satisfies sqlc's DBTX
var _ sqlc.DBTX = (*pgxpool.Pool)(nil)
var _ sqlc.DBTX = pgx.Tx(nil)
var _ = pgconn.CommandTag{}

func (s *Store_) CreateValidation(ctx context.Context, userID, idea, ideaContext, depth string) (sqlc.Validation, error) {
	return s.q.CreateValidation(ctx, sqlc.CreateValidationParams{
		UserID: userID, Idea: idea, Context: pgtype.Text{String: ideaContext, Valid: true}, Depth: depth,
	})
}

func (s *Store_) CreateValidationDailyQuota(ctx context.Context, userID, idea, ideaContext, depth string, dailyLimit int64) (sqlc.Validation, error) {
	return s.withUserQuotaLock(ctx, userID, func(q *sqlc.Queries) (sqlc.Validation, error) {
		v, err := q.CreateValidationDailyQuota(ctx, sqlc.CreateValidationDailyQuotaParams{
			UserID: userID, Idea: idea, Context: pgtype.Text{String: ideaContext, Valid: true}, Depth: depth, Column5: dailyLimit,
		})
		if errors.Is(err, pgx.ErrNoRows) {
			return v, ErrQuotaExhausted
		}
		return v, err
	})
}

func (s *Store_) CreateValidationMonthlyQuota(ctx context.Context, userID, idea, ideaContext, depth string, monthlyLimit int64) (sqlc.Validation, error) {
	return s.withUserQuotaLock(ctx, userID, func(q *sqlc.Queries) (sqlc.Validation, error) {
		v, err := q.CreateValidationMonthlyQuota(ctx, sqlc.CreateValidationMonthlyQuotaParams{
			UserID: userID, Idea: idea, Context: pgtype.Text{String: ideaContext, Valid: true}, Depth: depth, Column5: monthlyLimit,
		})
		if errors.Is(err, pgx.ErrNoRows) {
			return v, ErrQuotaExhausted
		}
		return v, err
	})
}

// withUserQuotaLock serializes quota-gated creates per user (audit H-2).
// A bare INSERT..WHERE COUNT(*) < limit is still racy under READ COMMITTED:
// two concurrent transactions can both count below the cap before either
// commits (proven by store_pg_test.go). Taking a per-user advisory
// transaction lock first forces the gated INSERT to run on a snapshot that
// observes the prior transaction's committed row.
func (s *Store_) withUserQuotaLock(ctx context.Context, userID string, fn func(q *sqlc.Queries) (sqlc.Validation, error)) (sqlc.Validation, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return sqlc.Validation{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }() // no-op after commit
	q := s.q.WithTx(tx)
	if err := q.LockUserQuota(ctx, userID); err != nil {
		return sqlc.Validation{}, err
	}
	v, err := fn(q)
	if err != nil {
		return sqlc.Validation{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return sqlc.Validation{}, err
	}
	return v, nil
}

func (s *Store_) GetValidation(ctx context.Context, id, userID string) (sqlc.Validation, error) {
	v, err := s.q.GetValidation(ctx, sqlc.GetValidationParams{ID: id, UserID: userID})
	if errors.Is(err, sql.ErrNoRows) {
		return v, ErrNotFound
	}
	return v, err
}

func (s *Store_) GetPublicValidation(ctx context.Context, id string) (sqlc.Validation, error) {
	v, err := s.q.GetValidationPublic(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return v, ErrNotFound
	}
	return v, err
}

func (s *Store_) ListByUser(ctx context.Context, userID string, limit, offset int32) ([]sqlc.Validation, error) {
	return s.q.ListValidationsByUser(ctx, sqlc.ListValidationsByUserParams{UserID: userID, Limit: limit, Offset: offset})
}

func (s *Store_) CountByUserToday(ctx context.Context, userID string) (int64, error) {
	return s.q.CountValidationsByUserToday(ctx, userID)
}

func (s *Store_) UpdateStatus(ctx context.Context, id, status, step string) error {
	return s.q.UpdateValidationStatus(ctx, sqlc.UpdateValidationStatusParams{ID: id, Status: status, Step: pgtype.Text{String: step, Valid: true}})
}

func (s *Store_) UpdateProgress(ctx context.Context, id, status, step string, queries, subreddits, result, summary json.RawMessage, errMsg *string) error {
	p := sqlc.UpdateValidationProgressParams{
		Status: status,
		Step:   step,
		ID:     id,
	}
	set := func(dst *[]byte, src json.RawMessage) {
		if src != nil {
			*dst = src
		}
	}
	set(&p.Queries, queries)
	set(&p.Subreddits, subreddits)
	set(&p.Result, result)
	set(&p.Summary, summary)
	if errMsg != nil {
		p.Error = pgtype.Text{String: *errMsg, Valid: true}
	}
	return s.q.UpdateValidationProgress(ctx, p)
}

func (s *Store_) CountMonthlyBilledCalls(ctx context.Context) (int64, error) {
	return s.q.CountMonthlyBilledCalls(ctx)
}

func (s *Store_) UpsertUser(ctx context.Context, clerkID, email string) (sqlc.User, error) {
	return s.q.UpsertUser(ctx, sqlc.UpsertUserParams{ClerkID: clerkID, Email: email})
}

func (s *Store_) GetUserByID(ctx context.Context, id string) (sqlc.User, error) {
	return s.q.GetUserByID(ctx, id)
}

func (s *Store_) SetUserSubscription(ctx context.Context, userID, subscription string, polarCustomerID *string) error {
	// sqlc renders COALESCE($3::text, ...) as an unnamed third param; nil
	// pointer maps to SQL NULL so the existing customer id is preserved.
	p := sqlc.SetUserSubscriptionParams{ID: userID, Subscription: subscription}
	if polarCustomerID != nil {
		p.Column3 = *polarCustomerID
	}
	return s.q.SetUserSubscription(ctx, p)
}

func (s *Store_) RecordWebhookEvent(ctx context.Context, id, provider string) error {
	return s.q.InsertWebhookEvent(ctx, sqlc.InsertWebhookEventParams{ID: id, Provider: provider})
}

func (s *Store_) CountByUserThisMonth(ctx context.Context, userID string) (int64, error) {
	return s.q.CountValidationsByUserThisMonth(ctx, userID)
}

func (s *Store_) GetValidationWithUser(ctx context.Context, id string) (sqlc.GetValidationWithUserRow, error) {
	row, err := s.q.GetValidationWithUser(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return row, ErrNotFound
	}
	return row, err
}

func (s *Store_) ListCompletedByIDs(ctx context.Context, ids []string) ([]sqlc.Validation, error) {
	return s.q.ListCompletedByIDs(ctx, ids)
}

func (s *Store_) InsertComparison(ctx context.Context, userID, aID, bID string) (sqlc.Comparison, error) {
	return s.q.InsertComparison(ctx, sqlc.InsertComparisonParams{UserID: userID, ValidationAID: aID, ValidationBID: bID})
}

// pgTextPtr maps a Go string pointer to pgtype.Text (nil → invalid).
func pgTextPtr(s *string) pgtype.Text {
	if s == nil {
		return pgtype.Text{}
	}
	return pgtype.Text{String: *s, Valid: true}
}

// ---- reddit.CacheStore + reddit.UsageRecorder adapters (DB-backed) ----

// DBStore bridges sqlc rows to the reddit package's cache and usage
// interfaces. TrackedSource passes the validation ID explicitly, so no
// extra scoping state is needed here.
type DBStore struct {
	q *sqlc.Queries
}

// NewDBStore builds the reddit-side adapter over a pgx pool.
func NewDBStore(pool *pgxpool.Pool) *DBStore { return &DBStore{q: sqlc.New(pool)} }

func (d *DBStore) GetFetchCache(ctx context.Context, requestHash string) (reddit.CacheEntry, error) {
	row, err := d.q.GetFetchCache(ctx, requestHash)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return reddit.CacheEntry{}, reddit.ErrCacheMiss
		}
		return reddit.CacheEntry{}, err
	}
	return reddit.CacheEntry{Response: row.Response, Blocked: row.Blocked}, nil
}

func (d *DBStore) PutFetchCache(ctx context.Context, entry reddit.CacheEntry, requestHash, endpoint string, params json.RawMessage, ttl time.Duration) error {
	return d.q.PutFetchCache(ctx, sqlc.PutFetchCacheParams{
		RequestHash: requestHash,
		Endpoint:    endpoint,
		Params:      params,
		Response:    entry.Response,
		Blocked:     entry.Blocked,
		ExpiresAt:   pgtype.Timestamptz{Time: time.Now().Add(ttl), Valid: true},
	})
}

func (d *DBStore) RecordFetchUsage(ctx context.Context, validationID, endpoint string, cached, blocked bool, statusCode, latencyMs int) error {
	p := sqlc.InsertFetchUsageParams{
		Endpoint: endpoint,
		Cached:   cached,
		Blocked:  blocked,
	}
	if validationID != "" {
		p.ValidationID = pgtype.Text{String: validationID, Valid: true}
	}
	if statusCode != 0 {
		p.StatusCode = pgtype.Int4{Int32: int32(statusCode), Valid: true}
	}
	if latencyMs != 0 {
		p.LatencyMs = pgtype.Int4{Int32: int32(latencyMs), Valid: true}
	}
	return d.q.InsertFetchUsage(ctx, p)
}

// Tallies returns cached and blocked call counts for one validation from
// fetch_usage — the billing split the e2e cost report prints.
func (d *DBStore) Tallies(ctx context.Context, validationID string) (cached, blocked int64, err error) {
	cached, err = d.q.CountUsageByValidationCached(ctx, pgtype.Text{String: validationID, Valid: true})
	if err != nil {
		return 0, 0, err
	}
	blocked, err = d.q.CountUsageByValidationBlocked(ctx, pgtype.Text{String: validationID, Valid: true})
	return cached, blocked, err
}

// ---- billing.Store adapter ----

// FindUserByPolarCustomerID resolves a Polar customer to a linked user.
func (s *Store_) FindUserByPolarCustomerID(ctx context.Context, polarCustomerID string) (billing.LinkedUser, error) {
	row, err := s.q.FindUserByPolarCustomerID(ctx, pgtype.Text{String: polarCustomerID, Valid: true})
	if err != nil {
		return billing.LinkedUser{}, err
	}
	return billing.LinkedUser{ID: row.ID}, nil
}

// FindUserByEmail resolves an email to a user (pre-link webhook path).
func (s *Store_) FindUserByEmail(ctx context.Context, email string) (billing.LinkedUser, error) {
	row, err := s.q.FindUserByEmail(ctx, email)
	if err != nil {
		return billing.LinkedUser{}, err
	}
	return billing.LinkedUser{ID: row.ID}, nil
}

// DeleteWebhookEvent rolls back idempotency so a failed apply can be
// retried by Polar's redelivery.
func (s *Store_) DeleteWebhookEvent(ctx context.Context, id string) error {
	return s.q.DeleteWebhookEvent(ctx, id)
}

// UpdateValidationDelta persists the Phase 5 delta document.
func (s *Store_) UpdateValidationDelta(ctx context.Context, id string, delta json.RawMessage) error {
	return s.q.UpdateValidationDelta(ctx, sqlc.UpdateValidationDeltaParams{ID: id, Delta: delta})
}

// SetParent links a re-validation child to its parent (PRD §4.5).
func (s *Store_) SetParent(ctx context.Context, childID, parentID string) error {
	return s.q.SetParent(ctx, sqlc.SetParentParams{ID: childID, ParentID: pgtype.Text{String: parentID, Valid: true}})
}
