// Command server is Grabistack's backend entrypoint. Phase 2+3 scope: boot
// the database, migrate, and serve the /v1 API with the in-process pipeline
// worker. The Phase 5 surface (revalidate, compare) mounts with it.
//
// Required env: DATABASE_URL, API_SHARED_SECRET, FETCHLAYER_API_KEY,
// LLM_API_URL, LLM_API_KEY, LLM_MODEL. Optional: PORT (8080),
// FETCHLAYER_MONTHLY_CALL_CEILING (circuit breaker), PIPELINE_MAX_SCORED.
package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/jackc/pgx/v5/pgxpool"
	_ "github.com/jackc/pgx/v5/stdlib" // database/sql driver for goose migrations

	"github.com/JeffreyOmoakah/grabistack-v3/internal/adapters/postgresql/migrations"
	"github.com/JeffreyOmoakah/grabistack-v3/internal/auth"
	"github.com/JeffreyOmoakah/grabistack-v3/internal/billing"
	"github.com/JeffreyOmoakah/grabistack-v3/internal/httpx"
	"github.com/JeffreyOmoakah/grabistack-v3/internal/reddit"
	"github.com/JeffreyOmoakah/grabistack-v3/internal/validations"
	"github.com/JeffreyOmoakah/grabistack-v3/pkg/llm"
)

func main() {
	if err := run(); err != nil {
		log.Fatalf("server: %v", err)
	}
}

// userSync adapts validations.Store to the auth middleware's UserSyncer.
type userSync struct{ store validations.Store }

func (u userSync) UpsertUser(ctx context.Context, clerkID, email string) (auth.User, error) {
	row, err := u.store.UpsertUser(ctx, clerkID, email)
	if err != nil {
		return auth.User{}, err
	}
	return auth.User{ID: row.ID, Subscription: row.Subscription}, nil
}

func run() error {
	dbURL := os.Getenv("DATABASE_URL")
	if dbURL == "" {
		return errors.New("DATABASE_URL is required (see .env.example)")
	}
	sharedSecret := os.Getenv("API_SHARED_SECRET")
	if sharedSecret == "" {
		return errors.New("API_SHARED_SECRET is required (fail-closed auth, security audit H-1); generate one with: openssl rand -base64 32")
	}
	port := os.Getenv("PORT")
	if port == "" {
		port = "8080"
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	// App pool: pgx native (sqlc's configured sql_package). One pool serves
	// every sqlc query, the cache, and usage accounting.
	poolCfg, err := pgxpool.ParseConfig(dbURL)
	if err != nil {
		return fmt.Errorf("parse DATABASE_URL: %w", err)
	}
	poolCfg.MaxConns = 10
	pool, err := pgxpool.NewWithConfig(ctx, poolCfg)
	if err != nil {
		return fmt.Errorf("open database pool: %w", err)
	}
	defer pool.Close()

	pingCtx, pingCancel := context.WithTimeout(ctx, 10*time.Second)
	defer pingCancel()
	if err := pool.Ping(pingCtx); err != nil {
		return fmt.Errorf("database unreachable: %w", err)
	}

	// Migrations: goose wants database/sql, so take one stdlib connection
	// from the same DATABASE_URL, migrate, and close it.
	sqlDB, err := sql.Open("pgx", dbURL)
	if err != nil {
		return fmt.Errorf("open migration connection: %w", err)
	}
	migCtx, migCancel := context.WithTimeout(ctx, 60*time.Second)
	err = migrations.Up(migCtx, sqlDB)
	migCancel()
	sqlDB.Close()
	if err != nil {
		return fmt.Errorf("apply migrations: %w", err)
	}
	log.Println("server: migrations applied")

	// LLM client (PRD v3.1: cost metrics are first-class; the sink feeds
	// e2e accounting and later per-validation token totals).
	llmCfg, err := llm.LoadConfig()
	if err != nil {
		return fmt.Errorf("LLM config: %w", err)
	}
	llmClient := llm.New(llmCfg)

	// FetchLayer source behind the cost-control decorator.
	redditCfg, err := reddit.LoadConfig()
	if err != nil {
		return fmt.Errorf("FetchLayer config: %w", err)
	}
	live := reddit.NewFetchLayerClient(redditCfg)
	dbStore := validations.NewDBStore(pool)
	store := validations.NewStore(pool)

	// Pipeline + worker (in-process per PRD v3.1 §5). The service builds a
	// fresh per-run budgeted source per job (shallow 8 / deep 20 calls).
	svc := validations.NewService(store, live, dbStore, dbStore, llmClient)
	if raw := os.Getenv("PIPELINE_MAX_SCORED"); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n > 0 {
			svc.MaxScored = n
		}
	}
	worker := validations.NewWorker(svc, ctx, 4)
	worker.Start()

	// API surface.
	ceiling := int64(0)
	if raw := os.Getenv("FETCHLAYER_MONTHLY_CALL_CEILING"); raw != "" {
		if n, err := strconv.ParseInt(raw, 10, 64); err == nil && n > 0 {
			ceiling = n
		}
	}
	handlers := validations.NewHandlers(store, worker, validations.HandlerConfig{
		FreeDailyLimit:     1,
		MonthlyCallCeiling: ceiling,
	})

	// Per-user rate limiting on the write-heavy routes (audit H-3). The
	// Next.js proxy edge adds its own coarse per-IP limits; this is the
	// in-process safety layer keyed by the resolved user id.
	rpm := 30
	if raw := os.Getenv("RATE_LIMIT_RPM"); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n > 0 {
			rpm = n
		}
	}
	rateLimiter := validations.NewRateLimiter(rpm)

	// Billing surface (PRD §4.3): webhook receiver + hosted-checkout URLs.
	billingHandlers := billing.NewHandlers(store, billing.HandlerConfig{
		WebhookSecret:   os.Getenv("POLAR_WEBHOOK_SECRET"),
		CheckoutBaseURL: os.Getenv("POLAR_CHECKOUT_BASE_URL"),
		ProductIDPro:    os.Getenv("POLAR_PRODUCT_ID_PRO"),
		ProductIDTeam:   os.Getenv("POLAR_PRODUCT_ID_TEAM"),
	})

	r := chi.NewRouter()
	r.Use(middleware.RequestID, middleware.Recoverer)
	// Audit M-1: security baseline on every response, including the public
	// report route (stored, largely-AI-generated JSON served at top level).
	r.Use(httpx.SecureHeaders)
	// RealIP honors X-Forwarded-For from any caller; only enable it when the
	// server is actually behind a trusted proxy (audit L-5).
	if os.Getenv("TRUST_PROXY") == "1" {
		r.Use(middleware.RealIP)
	}
	r.Get("/healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]string{"status": "ok"})
	})

	// /v1 with the shared-secret gate; the public report route is mounted
	// before the gate (PRD §4.2: reports are public). Billing mounts outside
	// the gate: the webhook's auth is its Polar signature (INV-8).
	r.Route("/v1", func(v1 chi.Router) {
		handlers.RegisterPublic(v1) // GET /validations/{id}/report — no gate
		billingHandlers.Register(v1)
		v1.Group(func(priv chi.Router) {
			priv.Use(auth.Middleware(sharedSecret, userSync{store}))
			priv.Use(rateLimiter.RateLimit)
			handlers.RegisterPrivate(priv)
		})
	})

	srv := &http.Server{
		Addr:              ":" + port,
		Handler:           r,
		ReadHeaderTimeout: 5 * time.Second,
	}

	errCh := make(chan error, 1)
	go func() {
		log.Printf("server: listening on :%s", port)
		errCh <- srv.ListenAndServe()
	}()

	select {
	case err := <-errCh:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return fmt.Errorf("listen: %w", err)
	case <-ctx.Done():
		log.Println("server: shutdown signal received")
		worker.Drain(30 * time.Second)
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := srv.Shutdown(shutdownCtx); err != nil {
			return fmt.Errorf("shutdown: %w", err)
		}
		log.Println("server: stopped cleanly")
		return nil
	}
}
