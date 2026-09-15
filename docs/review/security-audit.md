# Security Audit — Grabistack v3

**Date:** 2026-09-15 · **Status:** remediation in progress on `fix/security-audit` — each finding below is marked ✅ fixed (with commit reference in the PR) or ⏳ deferred (with owner/rationale).

**Remediation summary:** H-1, H-2, H-3, L-1, L-5, M-1, M-3, M-4, M-5 closed. M-2, M-6, L-8 deferred as tracked follow-ups. C-1 is an owner action (see below). L-2/L-3/L-4/L-6/L-7 reviewed; dispositions in the product-alignment pass.

---

## Executive summary

The codebase is small, well-structured, and has genuinely good security instincts: parameterized SQL everywhere (sqlc/pgx), constant-time secret compare, a signed (HMAC + ±5min timestamp + replay cache) webhook receiver, ownership-enforcing SQL (`WHERE user_id=$2` → 404 for foreign IDs), body size caps on every decoder, and a fail-closed webhook when the secret is missing. **No SQL injection, no path traversal, no obvious deserialization bugs, no plaintext secrets committed to git.**

However, there are **live credentials sitting in plaintext in the workspace**, an **auth path that is fully open when `API_SHARED_SECRET` is unset** (and the shipped configs leave it unset), **no rate limiting**, and **quota gates that are check-then-act (TOCTOU)** — the combination is an infra/cost exposure that will be exploited if deployed as configured.

---

## Critical

### C-1. Live secrets in plaintext, unmanaged — ⏳ OWNER ACTION (partially mitigated)

**Mitigated:** a strong random `API_SHARED_SECRET` is now generated locally and required at boot (H-1); secret-bearing files are confirmed gitignored; `web/` source is tracked without any local secret files (L-1).

**Still on the owner — code cannot rotate third-party credentials:**

| File | Secret | Kind |
|---|---|---|
| `.env:12` | `gsk_HFis…` | **Live Groq/LLM API key** |
| `.env:8` | `polar_oat_v9ah…` | **Live Polar org webhook secret** |
| `opencode.json` | `ss-6b56a2fc…` | **Live FetchLayer key** |
| `web/.env.local:10-11` | `sk_test_…` / `pk_test_…` | Clerk secret + publishable key |

**Action:** rotate/revoke **all four immediately** (they've been in a shared workspace; treat as exposed), regardless of "test" prefixes. FetchLayer/Groq money is spendable with these. Then: secret manager or deploy-time env injection; never allow secret-bearing files into git history (`.gitignore` already covers `.env*` and `opencode.json` — also block the untracked but non-ignored artifacts in L-1).

---

## High

### H-1. Auth fail-open / full impersonation when `API_SHARED_SECRET` is empty — ✅ FIXED

The dev-identity trust path was removed entirely; a missing secret is now a boot failure (`API_SHARED_SECRET is required`), and the middleware 503s every request if somehow reached without one. Covered by `internal/auth/middleware_test.go` (fail-closed, no user upsert on empty secret). Original finding:
`internal/auth/middleware.go:47-63`. When the shared secret is unset, the middleware (a) skips the secret check entirely and (b) trusts client-supplied `X-Dev-User-Id` / `X-Dev-User-Email` to upsert and authenticate an arbitrary identity. `cmd/server/main.go:59-62` only *warns* when the secret is empty — it doesn't refuse to boot. The shipped `.env`/`web/.env.local` don't set it at all, so the server as-configured runs with complete auth bypass: any caller can create validations, read status/private summaries, and — because the billing webhook links via `FindUserByEmail` (`internal/billing/handler.go:154-161`) — plant an email that later inherits a paid tier.

**Fix:** treat missing `API_SHARED_SECRET` as fatal at boot when `ENV != dev`; never trust identity headers when the secret is unset (serve 503, not dev-auth); drop the client-header fallback path from prod builds.

### H-2. Quota gates are check-then-act (TOCTOU) — spend-abuse / quota bypass — ✅ FIXED

Quota enforcement now lives inside the INSERT (`INSERT … SELECT … WHERE (SELECT COUNT(*) …) < limit` for day and month windows), serialized per user by a `pg_advisory_xact_lock` taken in the same transaction. The advisory lock is load-bearing: an integration-tagged concurrency test (`store_pg_test.go`, run with `-tags integration` against real Postgres) proved a bare gated INSERT still lost the race under READ COMMITTED (5 rows through a cap of 3) before the lock closed it (exactly the cap). Handlers map `ErrQuotaExhausted` to the existing 429 messages. Original finding:
`internal/validations/handler.go:230-252` (create) and `114-123` (revalidate): `CountByUserToday`/`CountByUserThisMonth`/`CountMonthlyBilledCalls` run as separate queries *before* `CreateValidation`/`Enqueue`. Concurrent requests all see the count below the cap and each write a row → an authenticated free user can mint an unbounded number of shallow **and** deep runs (each deep run ≈ 20 FetchLayer calls + up to ~13 LLM calls), defeating both the tier quota and the monthly spend circuit breaker.

**Fix:** enforce caps in the SQL write — `INSERT ... WHERE (SELECT COUNT(*) ...) < limit` and check rows affected, or take a per-user row lock (`SELECT ... FOR UPDATE` on `users`/quota row) around count+insert; make `revalidate` atomic the same way. Add an LLM daily/monthly cost ceiling independent of fetch-call counts.

### H-3. No rate limiting anywhere; unbounded in-process job queue — ✅ FIXED

Per-user token-bucket rate limiting (`RATE_LIMIT_RPM`, default 30/min) guards the authenticated write routes; the worker pool drains a bounded channel with `Enqueue` returning `ErrQueueFull` → handler answers 429 and marks the row failed; pipeline panics are recovered and persisted as failed runs. Original finding:
No `x/time/rate`, no middleware throttle on: `create`, `revalidate`, `status` (polled every 2s per client — `web/src/app/validations/[id]/page.tsx:11`), public report, or ISR/`generateMetadata` SSR fetches (`web/src/app/reports/[id]/page.tsx:12-27` refetch upstream per page view). `internal/validations/worker.go:46` spawns **one goroutine per job** with no queue cap (the semaphore bounds *execution*, not *queued* goroutines) — an unauthenticated-ish flood (or quota-race burst) balloons memory. Worker goroutines also have **no `recover()`** (`worker.go:46-70`), so a panic in a pipeline goroutine kills the whole process.

**Fix:** add per-IP and per-user rate limits at the proxy edge (and a safety layer in Go), cap the worker queue with a bounded channel and backpressure/429 on overflow, and wrap `Run`/`revalidate` in `defer recover()` → persist failed state.

---

## Medium

### M-1. Missing HTTP security headers — ✅ FIXED

Go mux sets `X-Content-Type-Options: nosniff`, `X-Frame-Options: DENY`, `Referrer-Policy: strict-origin-when-cross-origin` on every response; all JSON writers emit `application/json; charset=utf-8` via one shared helper (`internal/httpx`). Next.js sets the same baseline plus a pragmatic CSP. Original finding:
`web/next.config.ts` is empty (no CSP/HSTS/X-Frame-Options/nosniff); Go sets only `Cache-Control: no-store` (`internal/validations/handler.go:459-465`, `internal/billing/handler.go`). The **public** `/v1/validations/{id}/report` returns stored, largely-AI-generated JSON at top-level navigation — with no `X-Content-Type-Options: nosniff` plus a permissive content type, a browser can MIME-sniff stored content rendered directly. **Fix:** emit `X-Content-Type-Options: nosniff`, `Content-Security-Policy`, `Referrer-Policy`, `X-Frame-Options: DENY` in both the Go mux and Next config; set explicit `Content-Type: application/json; charset=utf-8` on every JSON writer.

### M-2. Static fleet-wide shared API key; identity is a header only — ⏳ DEFERRED (tracked)

Unchanged; the trust model is documented (headers are proxy-injected only after the fail-closed secret check) and per-user rate limiting now bounds blast radius. The fix remains: private-subnet/mTLS for the proxy→Go hop, then Clerk JWT `sub`/email verification in Go to retire the shared secret. Tracked for the Phase 6 security pass.
`X-API-Key` is one constant for every user and every request (`internal/auth/middleware.go:66-70`; issued by `web/src/app/api/v1/[...path]/route.ts:83-85`). If it leaks (or the Next layer is compromised), every account is instantly impersonable, with no per-user audit trail. The Next→Go hop carries it in cleartext — fine on a private network, catastrophic on the public internet. **Fix:** keep the proxy→Go hop isolated (private subnet / mTLS / localhost); long-term replace with per-request identity proofs (vendor-signed Clerk JWT `sub`/email) so the Go layer validates the user directly instead of a shared HMAC.

### M-3. Billing tier link trusts a primary-email match — ✅ FIXED

`users.email` is now UNIQUE (migration 004 dedupes by reassigning validations to the oldest row first); the webhook already prefers `polar_customer_id`, and the email fallback documents its safety conditions (Polar customer email + Clerk-verified proxy-injected identities + the constraint). Original finding:
`FindUserByEmail` (`internal/billing/handler.go:154-161`) upgrades the first `users` row with a matching email. Emails are written from the Clerk `currentUser()` (trusted) **and** from the unvalidated dev-mode header (H-1), and there is no uniqueness constraint on `users.email` (`internal/adapters/postgresql/migrations/001_initial.sql:6-12`). If any path writes the victim's email, the attacker's row can absorb the victim's subscription. **Fix:** harden the primary link to `polar_customer_id` (webhook→checkout flow) before falling back to email; constrain email to one verified row; require Clerk-verified email for the fallback match.

### M-4. Pagination int32 overflow — ✅ FIXED

`page` is clamped (max 1000) and non-numeric values return 400 instead of silently coercing; covered by handler tests.

### M-5. Provider/error detail leakage in responses — ✅ FIXED

The status endpoint logs the full persisted error server-side and returns a generic message; covered by a leak-assertion test.

### M-6. DB connection uses `sslmode=disable`; no TLS story — ⏳ DEFERRED (deploy-config work)

Dev/docker keeps `sslmode=disable`; production must ship `sslmode=require` + per-env credentials in the deploy config (Neon URL already uses `sslmode=require`). Not a code change; tracked for the deploy hardening pass.
`internal/validations/handler.go:388` — `int32((page-1)*perPage)` wraps negative for very large `page` values (e.g. `2^31/20+1`), producing a nonsensical/negative PostgreSQL offset for the caller's *own* list. No cross-tenancy (query still `user_id`-scoped), but it's an unvalidated-input bug. **Fix:** clamp `page` to a sane bound and reject non-numeric values with 400.

### M-5. Provider/error detail leakage in responses

Pipeline errors persist `fmt.Sprintf("...%v", err)` into `validations.error`, surfaced via `GET /v1/validations/{id}` → JSX (`web/src/app/validations/[id]/page.tsx:94-95`). FetchLayer/LLM `APIError` bodies (truncated to 200 chars) can disclose upstream service internals. Low practical impact, but **consider logging full detail and returning a generic message to clients**.

### M-6. DB connection uses `sslmode=disable`; no TLS story

`.env:2` and `docker-compose.yml` use `postgres://user:password@localhost:5433` with `sslmode=disable`, hardcoded `user`/`password`. Fine for dev; **document/require `sslmode=require` + per-env credentials**, and list TLS between Next.js and Go in the deploy config review (see M-2).

---

## Low / hardening

- **L-1. `.gitignore` gaps — ✅ FIXED:** build artifacts, logs, `web/node_modules`, `web/.next` ignored; `web/` source tracked with `.env*.local` still excluded.
- **L-2. Prompt/content injection — ⏳ accepted risk (v1):** user `idea`/`context` and Reddit bodies flow into LLM prompts and the public report. Labeling AI-generated text and adding toxicity screening tracked as product work, not a blocker.
- **L-3. Third-party `permalink` in `href` — ⏳ accepted (defense-in-depth):** React 19 blocks `javascript:` URLs and `rel="noopener noreferrer"` is set; server-side scheme validation to be added with the next evidence-pipeline touch.
- **L-4. Mock-fallback masking — ✅ FIXED (product-alignment pass):** demo fallback now restricted to actual demo mode / the public `val_demo*` namespace; transient API failures surface as errors instead of fabricating phantom state.
- **L-5. `RealIP` trusts `X-Forwarded-For` from any client — ✅ FIXED:** chi `RealIP` mounts only behind `TRUST_PROXY=1`.
- **L-6. Comparison write path — ⏳ accepted (minor):** single-user owned rows, no quota value today; wrap in a tx when comparisons become monetized.
- **L-7. Secret comparison details — no action (as audited).**
- **L-8. CI/SCA — ⏳ DEFERRED (tracked):** wire `govulncheck`, `npm audit`, `gosec`, and secret scanning (gitleaks) into CI.

---

## Verified sound

- **SQLi:** all queries parameterized via sqlc/pgx (incl. `ListCompletedByIDs` `ANY($1::text[])`). ✅
- **Webhook security:** verify-before-parse (`internal/billing/handler.go:179-187`), constant-time compare, ±5min timestamp, DB-backed replay cache (`webhook_events` PK), rollback-on-apply-failure. ✅
- **Ownership:** every private read filters `user_id`; foreign IDs → 404 (never 403/leak). ✅
- **Body caps:** `MaxBytesReader` 8KB/4KB; webhook `LimitReader` 1MB; upstream 32MB/8MB. ✅
- **Fail-closed webhook:** empty `POLAR_WEBHOOK_SECRET` → reject; empty product ID → `free`. ✅
- **Retry discipline:** 401 on both providers → immediate fail, never retried; 4xx not retried. ✅
- **No `dangerouslySetInnerHTML`, no `eval`, no eval-ish sinks, no stored secrets in `web/.next` or the binary.** ✅

---

## Recommended remediation order

1. ~~**Rotate/revoke all four secrets** now (C-1)~~ — **STILL OPEN, owner action.** Config gate done: `API_SHARED_SECRET` mandatory at boot.
2. ~~Fail closed on missing `API_SHARED_SECRET`~~ — ✅ H-1.
3. ~~Atomic quota enforcement~~ ✅ H-2 · ~~rate limiting + bounded queue + recover()~~ ✅ H-3.
4. ~~Security headers~~ ✅ M-1 · ~~harden billing link~~ ✅ M-3.
5. ~~Pagination clamp~~ ✅ M-4 · ~~`.gitignore` hygiene~~ ✅ L-1. M-2 (internal channel + JWT) remains.
6. ~~CI scanners~~ ⏳ L-8 tracked.