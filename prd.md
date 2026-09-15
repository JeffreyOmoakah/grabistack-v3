# Product Requirements Document

## Grabistack — The Reddit Demand Engine for Your SaaS Idea

**Version:** 4.0 (as-built snapshot)
**Date:** September 15, 2026
**Status:** Implemented — this document describes what the application actually does today, not a wishlist. Earlier versions (v3.1 and below) were design targets; where reality differs, reality won.

---

## 1. Product

Grabistack takes a SaaS idea and searches real Reddit conversations to answer one question: **are people already experiencing this problem and trying to solve it?**

Every validation produces a **public report** — raw evidence (real quotes, authors, subreddits, links), not manufactured scores.

### Who it is for

Indie founders and small teams deciding what to build next. The paying customer is a founder validating seriously (Pro) or a studio/research team validating in volume (Team).

### Core user journey (as implemented)

1. Visitor lands on the marketing page and can explore seeded examples **without an account** (example report, example comparison).
2. User signs in via Clerk and runs a validation at `/new`.
3. The pipeline expands the idea into search queries, resolves real subreddits, fetches Reddit evidence under a hard call budget, scores it with an LLM, clusters it, and writes a report (~40s).
4. The user watches live progress at `/validations/{id}`, then shares the public report at `/reports/{id}` — no auth required to view.
5. Pro/Team users can re-validate an idea for fresh discussions and compare two ideas side by side.
6. Upgrades happen through Polar.sh hosted checkout; the subscription webhook flips the tier instantly.

### Public vs authenticated experience

- **Public (no account):** landing page, pricing, the compare page (seeded example comparison for signed-out visitors), every `/reports/{id}` page including the permanently-public seeded showcase report, Clerk sign-in/sign-up.
- **Authenticated:** `/new`, `/dashboard`, `/validations/{id}`, and every write/read API beyond the public report.

---

## 2. Pages & Routes

| Route (Next.js) | Access | What it is |
|---|---|---|
| `/` | Public | Landing page: how it works, evidence categories, email capture |
| `/pricing` | Public | Free/Pro/Team tiers, Polar-hosted checkout CTAs |
| `/compare` | **Public** | Signed-out: seeded example comparison (interactive, refresh-persistent). Signed-in: live tool over your own completed validations |
| `/reports/{id}` | Public | SSR report page. The `val_demo*` namespace is the permanently-public seeded showcase (a real captured report); all other ids are user-generated reports, public by link |
| `/sign-in`, `/sign-up` | Public | Clerk-hosted auth flows |
| `/dashboard` | Protected | Your validations list (see §6) |
| `/new` | Protected | Idea submission form |
| `/validations/{id}` | Protected | Live pipeline progress polling |

Route protection lives in `web/src/proxy.ts` (Clerk middleware): `/dashboard(.*)`, `/new`, `/validations(.*)` redirect signed-out users to sign-in. `/compare` and `/reports/*` are intentionally public. Server-side API protection is independent and stricter (§8) — the frontend matcher is UX, not the security boundary.

---

## 3. Authentication (as implemented)

- **Provider:** Clerk (Google OAuth / email). Session lives in the browser; nothing about auth is trusted from client JS on the API path.
- **API boundary:** the browser never calls the Go API. A server-side Next.js proxy (`web/src/app/api/v1/[...path]/route.ts`) reads the Clerk session, builds a **fresh header set** (no client-supplied headers are forwarded), injects `X-User-Id` / `X-User-Email` (Clerk-verified identity) plus the shared secret as `X-API-Key`, and forwards.
- **Go gate:** `internal/auth` requires the shared secret (constant-time compare) before trusting identity headers. A missing `API_SHARED_SECRET` is a **boot failure** (fail-closed); there is no dev-bypass path. Requests without a valid secret are 401 — even with forged identity headers.
- **User record:** upserted into Postgres on every authenticated request, linked by `clerk_id`; `users.email` is UNIQUE (one row per address). Subscription is owned exclusively by the Polar webhook (§7).
- **Logout:** the Clerk `UserButton` ends the Clerk session; the proxy then has no session to read, so identity headers stop being injected. There is no separate app-side token to clear.
- **Ownership:** every private read/write filters `user_id`; a foreign id returns **404**, never 403 — probing ids reveals nothing.

---

## 4. Compare Experience (as implemented)

`/compare` is public and identity-aware:

- **Signed out:** the page loads the seeded examples instantly (no fetch): the two demo ideas ("AI study planner for university students" vs "Slack standup bot that reads Linear tickets") sit in the selectors and the seeded comparison verdict renders immediately. It is labeled "Example comparison". Re-picking the two ideas recomputes the seeded diff deterministically per (a,b) pair — refreshing always reproduces the same result. CTAs point at the example report and sign-up.
- **Signed in:** the selectors list **your** completed validations and Compare calls `POST /v1/compare`; the server diffs the stored summaries (no LLM) on demand rank, spending mentions, and pain volume, returns axis winners plus an overall winner and a narrative, and persists the comparison.
- Private data is never rendered to signed-out visitors — the public experience touches only the fixed seeded documents.

---

## 5. Seeded / Demo Data (as implemented)

Two distinct mechanisms:

1. **The seeded showcase (`val_demo*` namespace).** `web/src/lib/mock-data.ts` carries a real report captured from a live end-to-end run (real Reddit comments, authors, subreddits, permalinks, scores) plus matching dashboard and comparison fixtures. `getPublicReport` serves any `val_demo*` id identically in all modes, for all visitors, with **no session and no database row** — it is marketing content that happens to be a real report. The compare page's signed-out experience is built on the same fixtures.
2. **Demo mode.** When no Clerk publishable key is configured (`isDemoMode()`), the whole frontend runs on mock data: auth is bypassed, validation runs are simulated client-side, and every page renders. This is a deployment configuration, not a runtime fallback — see the security note below.

**Separation:** seeded ids are namespaced (`val_demo*`); a user's real validation can never collide with or be served as seeded content. The mock fallback in `api.ts` applies only to actual demo mode or the seeded namespace — transient API failures surface as errors, not fake state.

---

## 6. Dashboard (as implemented)

`/dashboard` (protected): paginated list (20/page) of your validations — idea, date, status badge, demand signal badge, and a per-row action (Report link when completed, status page otherwise). Newest first; Previous/Next pager; empty state pointing at `/new`; upgrade nudge to Pro. The header shows your free-tier daily allowance and total count. Navigation: NavBar → Dashboard (signed in), New validation, Compare, Pricing.

---

## 7. Monetization (as implemented)

| Tier | Price | Validations | Fetch depth | Features |
|---|---|---|---|---|
| Free | $0 | 1/day (atomic) | Shallow (~8 calls) | Full public reports, sharing |
| Pro | $9/mo | 100/mo (fair use) | Deep (~20 calls) | Re-validation, comparison, history |
| Team | $29/mo | 400/mo (fair use) | Deep (~20 calls) | All Pro (API access is future work) |

- Polar.sh hosted checkout; the app composes checkout URLs from config.
- `POST /v1/billing/webhook` verifies Standard Webhooks HMAC signatures (both Polar secret schemes, constant-time, ±5min tolerance) **before parsing**, is insert-first idempotent (replay → 202 no-op), links customers by `polar_customer_id` first then by (unique) email, and maps configured product ids to tiers — unknown products map to **free**, so nothing unexpected grants spend. The webhook is the *only* writer of `users.subscription`.
- Tier gates are enforced **atomically in SQL** (the quota check is part of the INSERT, serialized per user by an advisory transaction lock) — concurrent requests cannot race past daily/monthly caps.
- A global monthly billed-call ceiling (`FETCHLAYER_MONTHLY_CALL_CEILING`) trips a 503 circuit breaker — the spend backstop.
- Per-user rate limiting (token bucket, `RATE_LIMIT_RPM` default 30/min) guards authenticated write routes.

---

## 8. API (as implemented)

Base: Go service (chi) on `:8080`, `/healthz` public. All JSON responses carry `charset=utf-8` plus `nosniff` / frame-deny / referrer-policy headers.

| Endpoint | Auth | Behavior |
|---|---|---|
| `POST /v1/validations` | Shared secret + identity | 3–280 char idea, ≤2000 context. Tier gate **inside the INSERT** (atomic), circuit breaker, rate-limited. 202 `{id, status, report_url, eta_seconds, depth}`; 429 at quota or when the bounded worker queue is full; 503 at the spend ceiling |
| `GET /v1/validations/{id}` | Owner | Status polling `{id, status, step?, error?, created_at}`. Upstream error detail is logged server-side; clients get a generic message. Foreign id → 404 |
| `GET /v1/validations/{id}/report` | **Public** | The stored summary document (evidence clusters, AI summary, verdict, key findings, pain points). 404 until complete |
| `POST /v1/validations/{id}/revalidate` | Pro/Team owner | Re-runs the pipeline with the parent's stored queries, `sort: new` + coarsest covering time window, local `createdAt` filter, writes a delta doc; consumes one monthly quota slot (atomic) |
| `POST /v1/compare` | Owner of both ids | Server-side diff of stored summaries; persists to `comparisons` |
| `GET /v1/dashboard/validations?page=N` | Owner | 20/page, page clamped, non-numeric → 400 |
| `GET /v1/me` | Authenticated | `{id, email}` |
| `POST /v1/billing/webhook` | Signature (public route) | See §7 |
| `GET /v1/billing/checkout-url?tier=pro\|team` | Public route (harden later) | Composes the Polar hosted-checkout URL from env config; 503 when billing isn't configured |

Not implemented (do not reference): `GET /v1/validations/{id}/delta`, `GET /v1/comparisons/{id}`.

Pipeline steps (written to the DB and polled by the UI): `expanding_queries → resolving_communities → fetching_evidence → scoring → generating_report → complete`.

---

## 9. Data (as implemented)

PostgreSQL entities (sqlc + goose migrations, pgx/v5):

- `users` — clerk_id (unique), email (**unique**), subscription, polar_customer_id
- `validations` — user_id, parent_id (re-validation lineage), idea, context, status/step/depth, queries, subreddits, result, summary, delta (JSONB), error, fetch_calls/fetch_cached, timestamps
- `comparisons` — user_id, validation_a_id, validation_b_id
- `report_views` — validation_id, viewed_at, referrer
- `fetch_cache` — sha256(endpoint + canonical params) primary key, response items, 24h TTL (cache hits cost zero credits)
- `fetch_usage` — per-call accounting: validation, endpoint, cached/blocked, status, latency (feeds the circuit breaker)
- `reddit_posts`, `reddit_comments` — captured evidence snapshots (FetchLayer shape: bare ids, camelCase source fields, absolute permalinks, nullable parent post on comment search)
- `webhook_events` — insert-first webhook idempotency ledger

---

## 10. Tech Stack (as implemented)

| Layer | Technology |
|---|---|
| Frontend | Next.js 16 (App Router, Turbopack), React 19, Tailwind CSS v4, TypeScript, Clerk |
| API proxy | Next.js route handler (`/api/v1/*`) → Go API |
| Backend | Go (chi, sqlc over pgx/v5, goose migrations), in-process bounded worker pool |
| Database | PostgreSQL — docker (`:5433`) locally; Neon in cloud config (`sslmode=require`) |
| Reddit data | FetchLayer Reddit API (Bearer `ss-…`, POST endpoints, per-call billing) |
| LLM | Any OpenAI-compatible API via `LLM_*` env (`LLM_API_URL`, `LLM_API_KEY`, `LLM_MODEL`, optional `LLM_REASONING_EFFORT`) — Groq `openai/gpt-oss-20b` verified live |
| Payments | Polar.sh (hosted checkout + signed webhooks) |
| Local tooling | Makefile (`make run` sources `.env`, `make db-up`, `make e2e`), `cmd/e2e` runner, sqlc codegen |

---

## 11. Processing Pipeline & Cost Model (as implemented)

Expansion (LLM) → community resolution (FetchLayer `/search-communities`, `/community-details`) → evidence fetch (`/search-comments`, `/search`, `/post`; parallel, deduped, `blocked`-aware, request-hash cache) → heuristic prefilter → LLM relevance scoring (1–5, categorize) → clustering → report generation (LLM).

Call budgets are hard ceilings in code: **shallow 8 / deep 20 FetchLayer calls**; a budget-exhausted run finishes honestly with `partial: true`. Cache hits never consume budget. Measured live: a shallow run billed exactly 8/8 calls (~$0.016 at PAYG); LLM tokens are logged per run.

---

## 12. Security Posture (as implemented)

- Fail-closed auth: no secret, no boot; no dev-identity path; forged identity headers without the secret → 401.
- Atomic tier quotas (advisory-lock-serialized INSERT gates) — race-tested against real Postgres.
- Per-user rate limiting on write routes; bounded worker queue with backpressure (429 + row marked failed); panic-safe pipeline jobs.
- Webhook: verify-before-parse, dual-secret-scheme HMAC, replay ledger, rollback on apply failure, fail-closed when unconfigured.
- Ownership 404s, parameterized SQL throughout, 8KB/4KB body caps, 1MB webhook cap.
- Security headers (nosniff, frame-deny, referrer-policy, CSP) on both Next.js and the Go API.
- `X-Forwarded-For` honored only behind `TRUST_PROXY=1`.
- `docs/review/security-audit.md` tracks finding-by-finding status, including deferred items (shared-secret → JWT migration, prod TLS config, CI scanners).

---

## 13. Responsive Behavior (as implemented)

- **Mobile (<640px):** hamburger nav menu (Pricing / Compare / How it works / Sign in), single-column layouts, full-width tap targets, stacked compare selectors, stacked result cards, sticky compact header.
- **Tablet (640–1024px):** two-column compare results, three-across verdict stats, expanded padding, pricing grid at 3 columns on large tablets.
- **Desktop (>1024px):** full marketing layout, side-by-side compare cards, 1200px content max width.
- The seeded report page is fully readable at all widths; evidence clusters reflow single-column on mobile.

---

## 14. Build Status

- [x] Phase 0 — FetchLayer spike (evidence quality gate passed)
- [x] Phase 1 — Go data layer (source client, schema, migrations)
- [x] Phase 2 — Pipeline (budgets, cache, LLM client, scoring, report; live e2e verified)
- [x] Phase 3 — API surface (auth gate, CRUD, public reports, circuit breaker)
- [x] Phase 4 — Frontend (marketing site, auth flows, dashboard, public reports)
- [x] Phase 5 — Monetization & extras (Polar webhook/checkout, re-validation with delta, comparison view)
- [ ] Phase 6 (future) — multi-source validation, Reddit monitoring schedules, PDF export, email notifications, API access, team workspaces

## 15. Known Gaps / Next Work

- `GET /v1/billing/checkout-url` is mounted on a public route (harmless — it only composes a checkout URL) but should sit behind auth.
- Shared-secret header auth → Clerk JWT verification at the Go layer (Phase 6 security item).
- Production deploy config: `sslmode=require` + per-env credentials + proxy→Go channel isolation.
- CI: `govulncheck`, `gosec`, `npm audit`, secret scanning.
