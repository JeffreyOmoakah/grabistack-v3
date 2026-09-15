# Product Requirements Document

## Grabistack — The Reddit Demand Engine for Your SaaS Idea

**Version:** 3.1
**Date:** September 15, 2026
**Status:** Design (Post Data-Source Review — FetchLayer; Post Architecture Review)

> **Changelog v3.0 → v3.1** (architecture review)
> Phase 3's "done" middleware claim corrected — no Go code exists in this repo. Circuit breaker now rejects with 503 instead of queueing, and is documented as the sole global spend backstop. Ownership rules (404 on foreign IDs) added to the API contract. LLM cost restated as an unmeasured target with a heuristic prefilter to bound scoring. Re-validation gets an enum-window fallback and consumes monthly quota. Team API access marked Phase 6. `fetch_cache` gains a DB-size guard. Shared-secret leak added to the risk table.
>
> **Changelog v2.1 → v3.0**
> Reddit data now comes from **FetchLayer** (`api.fetchlayer.dev/reddit`) instead of the official Reddit API. This changes the fetch client, the pipeline shape, the comment schema, the cost model, and the tier limits. Sections 3, 4.3, 5, 7, 8, 9, 10, 12 are materially rewritten.

---

## 1. Problem

Founders validate SaaS ideas with gut feel, surveys, or AI-powered "validators" that generate vibes dressed up as data. These tools output numbers like "Demand: 78/100" — AI slop that tells you nothing.

The real signal exists on Reddit: thousands of people complaining about problems, asking for alternatives, and mentioning what they already pay. But this evidence is scattered across hundreds of subreddits, buried in threads, and impossible to find manually.

## 2. Product

Grabistack takes a SaaS idea and searches Reddit conversations to answer one question: **are people already experiencing this problem and trying to solve it?**

Every validation produces a **public report** — raw evidence, not manufactured scores. The evidence IS the product.

### Core Promise

> Give me your idea. I'll show you what actual people on Reddit are saying about the problem.

### What We Are NOT

- Not a score generator ("Demand: 78/100")
- Not a market size estimator
- Not a competitor analyzer
- We are an **evidence engine** — we find and present real conversations

## 3. How It Works

### User Flow

```
1. User signs in via Clerk (Google OAuth or email)
2. User enters SaaS idea (e.g., "AI bookkeeping for Nigerian SMEs")
3. System expands into search queries + candidate subreddits (LLM)
4. System resolves candidate subreddits against real ones (FetchLayer /search-communities)
5. System fetches comments and posts via FetchLayer, under a fixed call budget
6. System scores each comment for relevance (LLM)
7. System clusters results by evidence type
8. System generates narrative summary (LLM)
9. Public report is rendered at /reports/{id}
10. User can view in dashboard, re-validate, or compare
11. User shares the report link (no auth required to view)
```

**Step 4 is new.** Previously the LLM guessed 15-20 subreddit names and we hoped they existed. `/search-communities` returns real subreddits with descriptions and metadata, so subreddit targeting is grounded rather than hallucinated.

### Evidence Categories

Each Reddit comment is scored and categorized:

| Category | What It Means | Signal Strength |
|---|---|---|
| **Pain** | "I hate doing this manually" | 🟢 High |
| **Request** | "Is there a tool for X?" | 🟡 Medium-High |
| **Spending** | "I pay $X/mo for this" | 💰 Very High |
| **Awareness** | "I know about X but..." | 🟡 Medium |
| **Irrelevant** | Spam, promo, off-topic | ❌ Filtered |

**Key insight:** Spending mentions are 10x more valuable than complaints. Someone saying "I pay $300/month for terrible bookkeeping" is a pre-qualified customer.

### Report Format

Every validation produces a public report with:

- **Demand Signal** — Strong / Moderate / Limited / Niche
- **Total Discussions Found** — Raw count
- **Evidence Clusters** — Grouped by category with Reddit quotes, author, subreddit, link
- **AI Summary** — Narrative pattern analysis
- **Verdict** — Worth investigating / Niche / Market exists / Limited signal
- **Full Dataset** — View all threads

### Cold Case Handling

- Show all results honestly, even if only 3-5 threads
- Add context: "This is a very niche space" — now backed by real `memberCount` from `/community-details`, not a guess
- Suggest broadening the idea

## 4. Features

### 4.1 Core Validation Pipeline

Idea → subreddit resolution → FetchLayer comment/post search → evidence scoring → public report.

### 4.2 Authentication (Clerk — frontend-owned)

*Unchanged from v2.1.*

- **Providers:** Google OAuth, email/password, magic links (Clerk SDK inside the Next.js app)
- **Frontend:** Clerk lives entirely in the web app — provider, sign-in/up pages, route protection in the proxy
- **API boundary:** The browser never calls the Go API directly. A server-side proxy (`/api/v1/*` route handler) reads the Clerk session and forwards requests with `X-User-Id` / `X-User-Email` plus `X-API-Key`
- **Backend:** Go middleware requires the shared secret (`API_SHARED_SECRET`, constant-time compared) before trusting identity headers — no JWT/JWKS verification
- **User record:** Upserted into the local DB on every authenticated request, linked via `clerk_id`; all foreign keys use the internal `users.id`
- **Public reports:** No auth required — anyone with the link can view
- **All validations require auth** — no anonymous submissions
- Design rationale and migration history live in the v2 codebase (no auth doc in this repo)

### 4.3 Payments (Polar.sh)

| Tier | Price | Validations | Fetch Depth | Features |
|---|---|---|---|---|
| **Free** | $0 | 1/day | Shallow (~8 calls) | Basic reports, public sharing |
| **Pro** | $9/mo | 100/mo (fair use) | Deep (~20 calls) | Re-validation, history, comparison |
| **Team** | $29/mo | 400/mo (fair use) | Deep (~20 calls) | All Pro + multi-seat, API access (Phase 6) |

- Polar.sh hosted checkout — no card handling in our app
- Webhook signature verification on `/v1/billing/webhook`

**Why the limits changed:** Reddit data is no longer free. Every validation now costs real money in FetchLayer credits (see §10). "Unlimited" at $9/mo is an open-ended liability — a single scripted user can burn more than the subscription in a day. Fair-use caps are soft: over the cap the user sees a "you've hit this month's limit, here's why" screen rather than a hard 402. The Pro margin also depends on an LLM cost figure that has not been measured yet (see §10) — reprice after Phase 2 if the target is missed.

### 4.4 Validation History Dashboard

*Unchanged.* List view (idea, date, demand signal, status, actions), sort by date/demand signal, filter by status, pagination (20 per page).

### 4.5 Re-Validation ("Check for new discussions")

- Re-runs pipeline with same queries, using `sort: "new"` and a `time` filter for the window since the parent run — cheaper and more accurate than re-fetching everything and diffing
- **If `time` only accepts enum values** (Appendix A Q7): fetch the coarsest enum window covering the gap (e.g. `month`), then filter locally by `createdAt > parent.created_at` — dedup by comment ID makes this exact
- A re-validation consumes one slot of the tier's monthly quota: it spends a full fetch budget, so it is not free
- Delta computed at completion time (stored as JSON on child record)
- Shows new threads, changed demand signal, new evidence

### 4.6 Comparison View

*Unchanged.* Two ideas side by side, live status polling, diff on demand/spending/pain signals, error state with retry.

## 5. Technical Architecture

### Stack

| Layer | Technology | Cost |
|---|---|---|
| Frontend | Next.js (App Router) + Tailwind CSS | $0/mo (Vercel Hobby) |
| Auth | Clerk (frontend-only; shared-secret header gate at the API boundary) | $0/mo (free tier: 10k MAU) |
| Payments | Polar.sh | $0/mo (free until $1k MRR) |
| Backend | Go (chi router, sqlc, goose, pgx/v5) | $0/mo (Render free tier) |
| Database | Neon Postgres (serverless) | $0/mo (free tier: 0.5GB) |
| **Reddit data** | **FetchLayer Reddit API (`api.fetchlayer.dev/reddit`)** | **~$0.016–$0.040/validation** |
| LLM | MiMo 2.5 (Xiaomi, OpenAI-compatible) | target ≤ $0.02/validation — unmeasured, see §10 |
| Hosting | Vercel (frontend) + Render (backend) | $0/mo total |

**Total: $0/mo fixed + ~$0.036 (shallow) to ~$0.060 (deep) per validation, at the LLM cost target.**

### Why FetchLayer

| | Official Reddit API | FetchLayer |
|---|---|---|
| Auth | OAuth2 app registration, token refresh | Single Bearer key (`ss-...`) |
| Rate limits | Strict per-app caps to babysit | No documented req/min cap |
| Comment search | Not exposed — must fetch post then walk tree | `/search-comments` is a first-class endpoint |
| Maintenance | Terms and quotas change under you | Vendor absorbs breakage |
| Cost | $0 (but with hard caps) | ~$0.002/call |

The decisive one is `/search-comments`. Grabistack's unit of evidence **is the comment**, and the official API had no way to search comments directly — we would have had to search posts, then fan out one comment-tree fetch per post. FetchLayer collapses that into one call per query.

### FetchLayer Integration Facts

- **Base URL:** `https://api.fetchlayer.dev/reddit`
- **Auth:** `Authorization: Bearer ss-...` — no Reddit OAuth credentials required
- **Method:** every endpoint is `POST` with a JSON body
- **Billing:** 1 API call = 1 credit, regardless of result size. PAYG $1.99 / 1,000 requests ($0.00199/call), credits never expire. Subscriptions from $25/mo (15,000 calls).
- **Data is always live** — FetchLayer never serves cached results, so any caching is ours to build
- **Free tier:** 30 requests, no card — enough for smoke tests only (~1.5 deep validations)
- **Spec:** `https://fetchlayer.dev/documentation/reddit/openapi.json` — generate Go types from this rather than hand-writing them

### Endpoints We Use

| Endpoint | Purpose in Grabistack |
|---|---|
| `POST /search-communities` | Ground the LLM's subreddit guesses in real subreddits |
| `POST /community-details` | `memberCount` / `activeCount` for the niche-vs-dead verdict |
| `POST /search-comments` | **Primary evidence source.** Comment-level search, global or per-subreddit |
| `POST /search` | Post-level search — thread titles, comment counts, discovery |
| `POST /post` | Deep-dive: full comment tree on the highest-signal threads |
| `POST /community-posts` | Phase 2 — scheduled monitoring of specific subreddits |

Not used: `/user-*`, `/popular`, `/leaderboard`, `/explore`, `/resolve-url-type`.

### Response Shape Notes (these break the old schema)

- camelCase keys: `bodyText`, `createdAt`, `commentCount`, `subredditPrefixed`
- IDs are bare — no `t3_` / `t1_` prefix (`fullname` carries the prefixed form)
- `permalink` is an **absolute** URL, not a path
- `createdAt` is ISO 8601, not a Unix epoch
- **Every response carries `blocked` / `blockReason` / `blockedBodyText`** — a `200 OK` can still be a failed fetch. Check `blocked` before parsing `items`.
- `transport`, `scrapedAt`, `responseStatus`, `pagesScraped` are diagnostics worth logging
- **`/search-comments` returns no parent post ID** — only `parentPostTitle`, `parentPostAuthor`, `parentPostUrl`. The old `reddit_comments.post_id → reddit_posts(id)` NOT NULL FK cannot hold.

### The `pages` Lever

`/search`, `/search-comments`, `/community-posts` and `/post` all take a `pages` parameter, and FetchLayer's stated billing is per call, not per result. If that holds, `pages: 3, limit: 100` costs the same one credit as `pages: 1, limit: 10` and returns roughly 10-30x the evidence.

**This is the single biggest cost lever in the product and it must be verified before launch** — email FetchLayer and confirm in writing that `pages` is not metered. The budgets below assume `pages: 3`. If it turns out to be metered per page, deep-validation fetch cost triples to ~$0.12 and the Pro tier needs repricing.

### Backend Structure

```
grabistack/
├── cmd/server/main.go
├── internal/
│   ├── adapters/postgresql/
│   │   ├── migrations/
│   │   │   ├── 001_initial.sql
│   │   │   ├── 002_fetchlayer_shape.sql
│   │   │   └── migrations.go
│   │   └── sqlc/
│   │       ├── queries.sql
│   │       ├── db.go
│   │       ├── models.go
│   │       └── queries.sql.go
│   ├── auth/
│   │   ├── middleware.go   (shared-secret gate + user sync)
│   │   ├── handler.go
│   │   └── types.go
│   ├── billing/
│   │   ├── handler.go
│   │   ├── polar.go
│   │   └── types.go
│   ├── validations/
│   │   ├── handler.go
│   │   ├── types.go
│   │   ├── service.go
│   │   └── worker.go
│   ├── dashboard/
│   ├── compare/
│   ├── revalidate/
│   ├── reddit/                  ← domain layer, vendor-agnostic
│   │   ├── source.go            (Source interface — Search, SearchComments, Post, Communities)
│   │   ├── fetchlayer.go        (the one implementation)
│   │   ├── budget.go            (per-tier call budget + spend accounting)
│   │   ├── cache.go             (request-hash cache lookup/store)
│   │   └── types.go             (domain types; FetchLayer DTOs mapped here)
│   ├── scorer/
│   │   ├── scorer.go
│   │   ├── prompts.go
│   │   └── cluster.go
│   └── report/
│       ├── generate.go
│       └── types.go
├── pkg/
│   ├── httpserver/
│   └── llm/
├── sqlc.yaml
├── go.mod
├── Dockerfile
├── render.yaml
└── .env.example
```

**On the `Source` interface:** one interface, one implementation, one file. It exists so that a FetchLayer outage or price change is a swap, not a rewrite — that's worth ~40 lines. Do **not** build a provider registry, a plugin system, or a second implementation until there's a second provider.

Package stays named `reddit`, not `fetchlayer` — name it after the domain, not the vendor.

### Environment

```
FETCHLAYER_API_KEY=ss-...
FETCHLAYER_BASE_URL=https://api.fetchlayer.dev/reddit
FETCHLAYER_CONCURRENCY=6
FETCHLAYER_TIMEOUT=20s
FETCHLAYER_MONTHLY_CALL_CEILING=15000    # circuit breaker on spend
```

Removed: `REDDIT_CLIENT_ID`, `REDDIT_CLIENT_SECRET`, `REDDIT_USER_AGENT`.

### API Contract

*Auth, dashboard, revalidate, compare, and billing contracts unchanged from v2.1.*

#### Authentication

```
X-API-Key:    <API_SHARED_SECRET>   — shared secret, constant-time compared by middleware
X-User-Id:    <clerk user id>       — injected server-side from the Clerk session
X-User-Email: <user email>          — injected server-side
```

Middleware: 401 on invalid/missing `X-API-Key`, then upserts the user row and resolves the internal `users.id` onto the request context. Client-sent identity headers are never trusted.

**Ownership:** every `GET /v1/validations/{id}` status, `revalidate`, and `delta` call, `GET /v1/comparisons/{id}`, and both IDs in `POST /v1/compare` must belong to the authenticated user (`validations.user_id`); foreign IDs return **404**, not 403, so probing IDs reveals nothing. Only `GET /v1/validations/{id}/report` is public.

#### POST /v1/validations (Auth required)

```json
Request:  { "idea": "...", "context": "..." }
Response (202): {
  "id": "val_...",
  "status": "processing",
  "report_url": "/reports/val_...",
  "eta_seconds": 40,
  "depth": "deep"
}
```

`depth` is derived from the user's tier (`shallow` for Free, `deep` for Pro/Team) and returned so the UI can set expectations.

#### GET /v1/validations/{id} (Auth required)

Returns status, progress, or full result. Progress steps now include `resolving_communities`, `fetching_evidence`, `scoring`, `generating_report`.

#### Other endpoints

`GET /v1/validations/{id}/report` (public), `GET /v1/dashboard/validations`, `POST /v1/validations/{id}/revalidate`, `GET /v1/validations/{id}/delta`, `POST /v1/compare`, `GET /v1/comparisons/{id}`, `POST /v1/billing/webhook` — all unchanged.

### Processing Pipeline

```
1. Query Expansion (MiMo 2.5)
   Idea → 8-12 search queries + 10-15 candidate subreddit names
   Cost: LLM only

2. Community Resolution (FetchLayer)
   POST /search-communities × 1-2   → real subreddits, descriptions, NSFW flag
   POST /community-details × 0-2    → memberCount for niche verdict (deep only)
   Drops hallucinated subreddits before they waste fetch credits.

3. Evidence Fetch (FetchLayer, parallel, bounded by call budget)
   POST /search-comments × N   (pages: 3, limit: 100, sort: relevance|top)
   POST /search × M            (pages: 2, limit: 50)
   POST /post × K              (deep only — top-K highest-signal threads, depth: 4)
   Dedup by comment id. Check `blocked` on every response.

4. Relevance Scoring (MiMo 2.5, batched)
   Heuristic prefilter first (length, promo/spam markers, off-topic keywords) so LLM scoring stays bounded — target ≤ ~400 scored comments per deep run; constant tuned in Phase 2
   Score 1-5, categorize, filter >= 3

5. Report Generation (MiMo 2.5)
   Cluster, narrative, verdict
```

**Call budgets:**

| | Shallow (Free) | Deep (Pro/Team) |
|---|---|---|
| `/search-communities` | 1 | 2 |
| `/community-details` | 0 | 2 |
| `/search-comments` | 6 | 10 |
| `/search` | 1 | 3 |
| `/post` | 0 | 3 |
| **Total calls** | **8** | **20** |
| Fetch cost (PAYG) | $0.016 | $0.040 |
| LLM cost | target ≤ $0.02 (unmeasured) | target ≤ $0.02 (unmeasured) |
| **Total** | **≤ ~$0.036** | **≤ ~$0.060** |

The budget is a **hard ceiling enforced in code**, not a target. `budget.go` hands out call tokens; when the budget is exhausted the pipeline finishes with what it has. This is what keeps a pathological idea from costing $5.

**Concurrency:** FetchLayer advertises ~3s average response and no req/min cap. 20 sequential calls is 60s, which blows the 45s ETA. Run 6 concurrent with a bounded worker pool → ~12-15s of fetch, ~25s of LLM, ~40s total.

### Caching

FetchLayer never serves cached data, so the cache is ours. This is now a cost control, not a politeness measure.

- `fetch_cache` keyed by `sha256(endpoint + canonical_json(params))`, 24h TTL
- Cache hit = zero credits spent. Two users validating similar ideas in the same day share fetches.
- **Re-validation bypasses the cache** — freshness is the whole point of that feature
- Store the raw response **items** rather than the full envelope for large payloads, and skip caching any response above a size cap — `fetch_cache` shares a 0.5GB free-tier Neon database with everything else, and a good viral day must not fill it and take the product down
- Daily cleanup deletes expired rows; the cache is the first thing trimmed if the DB ceiling nears

### Database Schema (PostgreSQL)

```sql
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

CREATE TABLE reddit_posts (
    id            TEXT PRIMARY KEY,                  -- bare id, no t3_ prefix
    fullname      TEXT DEFAULT '',
    subreddit     TEXT NOT NULL,
    title         TEXT NOT NULL,
    body_text     TEXT DEFAULT '',                   -- was selftext
    score         INTEGER DEFAULT 0,
    comment_count INTEGER DEFAULT 0,
    author        TEXT DEFAULT '',
    permalink     TEXT DEFAULT '',                   -- absolute URL
    flair         TEXT DEFAULT '',
    nsfw          BOOLEAN NOT NULL DEFAULT FALSE,
    created_at_utc TIMESTAMPTZ NOT NULL,
    cached_at     TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE reddit_comments (
    id                 TEXT PRIMARY KEY,             -- bare id, no t1_ prefix
    post_id            TEXT REFERENCES reddit_posts(id) ON DELETE SET NULL,
    -- NULLABLE: /search-comments returns no parent post id.
    parent_post_title  TEXT DEFAULT '',
    parent_post_author TEXT DEFAULT '',
    parent_post_url    TEXT DEFAULT '',
    subreddit          TEXT NOT NULL DEFAULT '',     -- denormalized; comment search gives it directly
    body_text          TEXT NOT NULL,
    score              INTEGER DEFAULT 0,
    reply_count        INTEGER DEFAULT 0,
    author             TEXT DEFAULT '',
    permalink          TEXT DEFAULT '',              -- absolute URL
    depth              INTEGER DEFAULT 0,
    created_at_utc     TIMESTAMPTZ NOT NULL,
    cached_at          TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE fetch_cache (
    request_hash  TEXT PRIMARY KEY,                  -- sha256(endpoint + canonical params)
    endpoint      TEXT NOT NULL,
    params        JSONB NOT NULL,
    response      JSONB NOT NULL,
    blocked       BOOLEAN NOT NULL DEFAULT FALSE,
    fetched_at    TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    expires_at    TIMESTAMPTZ NOT NULL
);

CREATE TABLE fetch_usage (
    id            BIGSERIAL PRIMARY KEY,
    validation_id TEXT REFERENCES validations(id) ON DELETE CASCADE,
    endpoint      TEXT NOT NULL,
    cached        BOOLEAN NOT NULL DEFAULT FALSE,
    blocked       BOOLEAN NOT NULL DEFAULT FALSE,
    status_code   INTEGER,
    latency_ms    INTEGER,
    created_at    TIMESTAMPTZ NOT NULL DEFAULT NOW()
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

CREATE INDEX idx_users_clerk            ON users(clerk_id);
CREATE INDEX idx_validations_user       ON validations(user_id);
CREATE INDEX idx_validations_status     ON validations(status);
CREATE INDEX idx_validations_created    ON validations(created_at);
CREATE INDEX idx_validations_parent     ON validations(parent_id);
CREATE INDEX idx_reddit_posts_subreddit ON reddit_posts(subreddit);
CREATE INDEX idx_reddit_comments_post   ON reddit_comments(post_id);
CREATE INDEX idx_reddit_comments_sub    ON reddit_comments(subreddit);
CREATE INDEX idx_fetch_cache_expires    ON fetch_cache(expires_at);
CREATE INDEX idx_fetch_usage_validation ON fetch_usage(validation_id);
CREATE INDEX idx_fetch_usage_created    ON fetch_usage(created_at);
CREATE INDEX idx_comparisons_user       ON comparisons(user_id);
CREATE INDEX idx_report_views_validation ON report_views(validation_id);
```

## 6. Public Reports (SEO / Viral)

*Unchanged.* SSR by Next.js, SEO optimized, shareable clean URL with no auth, view tracking with referrer.

## 7. Rate Limiting & Access Control

| Endpoint | Free | Pro ($9/mo) | Team ($29/mo) |
|---|---|---|---|
| POST /validations | 1/day, shallow | 100/mo, deep | 400/mo, deep |
| GET /reports/* | ✅ | ✅ | ✅ |
| GET /dashboard | ✅ | ✅ | ✅ |
| POST /revalidate | ❌ | ✅ | ✅ |
| POST /compare | ❌ | ✅ | ✅ |
| API access | ❌ | ❌ | Phase 6 |

**Global spend circuit breaker:** if non-cached (billed) FetchLayer calls this month exceed `FETCHLAYER_MONTHLY_CALL_CEILING`, new validations are **rejected with 503 and an honest "service at capacity" message** — same philosophy as the tier caps; nothing queues. In-flight validations finish their run. `blocked: true` responses count as billed until Appendix A Q2 is answered (conservative). An alert fires when the breaker trips; it is operator work to raise the ceiling or absorb the spend. This is the thing that stops a bad week from becoming a bad bill. Build it in v1, not "later".

**The ceiling is the only global backstop.** Identity headers are forgeable by anyone holding `API_SHARED_SECRET` (see §4.2), so per-user tier limits do not defend the spend against a leaked secret. A period of abnormal user-upsert volume (fresh `clerk_id`s per IP pattern, sudden rate change) should page an operator. Real JWT/JWKS session verification stays on the Phase 6 list.

## 8. Error Handling

- **`blocked: true` in a 200 response** — treat as a soft failure, not success. Retry once with backoff; if still blocked, continue the pipeline with partial evidence and note it in the report. Log `blockReason`. **Open question for FetchLayer: is a blocked response billed?**
- **FetchLayer 401** — key revoked or credits exhausted. Fail fast, alert, do not retry. Distinguish this from user-facing errors.
- **FetchLayer 5xx / timeout** — exponential backoff, 2 attempts, then drop that one call and continue. A single failed query should never fail a validation.
- **Budget exhausted** — finish the report with what was gathered; mark `partial: true` in the result. Never silently overspend.
- **LLM failure:** exponential backoff (3 attempts), mark failed
- **No results:** Return "Limited data" report, still useful
- **Polar.sh webhook:** Signature verification, log + retry on failure

## 9. MVP Scope & Build Order

Phases are ordered so the riskiest unknown — real FetchLayer response quality — gets tested first, before any UI exists.

### Phase 0 — Spike (before anything else)

- [x] Sign up for FetchLayer free tier (30 requests)
- [x] Hand-run `/search-comments`, `/search`, `/search-communities` against a real candidate idea — `cmd/spike` does this repeatably (1 idea run this phase; 3-idea breadth still open)
- [x] Confirm: is the comment evidence actually good enough to build a product on? — **posts yes, comments only with scoring** (see `docs/design/phase-0-1/design.md` §12)
- [ ] Confirm with FetchLayer in writing: is `pages` metered? are `blocked` responses billed? — *still open; spike observed ~10 comments/page at pages:3, so Q4 (max usable limit) matters too*
- [x] Capture 5-10 real responses as JSON fixtures — 5 live fixtures + 1 synthetic `/post` fixture committed

**Gate: if the evidence quality is poor, stop here.** Everything downstream assumes this works.

### Phase 1 — Data layer

- [x] Go module scaffold (chi, sqlc, goose, pgx/v5)
- [x] Neon Postgres connection + `001_initial.sql` + `002_fetchlayer_shape.sql` — boot + migrate verified code-complete; no live Neon instance was available this phase
- [x] Generate Go types from the FetchLayer OpenAPI spec — hand-written DTOs against the verified spec (codegen left to Phase 2 if drift becomes a problem)
- [x] `internal/reddit`: `Source` interface, FetchLayer impl, domain type mapping
- [x] `blocked` / error handling in the client — blocked-as-result, 401 fail-fast, 5xx backoff, all under test
- [x] Table-driven tests against the Phase 0 fixtures (zero live calls in CI)

### Phase 2 — Pipeline

- [x] `budget.go` — per-tier call ceiling, token handout, `fetch_usage` accounting — **live-verified: a shallow run spent exactly its 8-call ceiling, zero overspend**
- [x] `cache.go` — request-hash cache with TTL
- [x] LLM client (`pkg/llm`, OpenAI-compatible; works with Groq `openai/gpt-oss-20b`) — 429 TPM cooldown and real JSON mode added after live e2e caught both
- [x] Query expansion → community resolution → evidence fetch, with bounded concurrency
- [x] Heuristic prefilter + scorer + clustering (prefilter caps LLM-scored volume, see §5 step 4)
- [x] Report generation
- [x] End-to-end: one idea in, one report JSON out, measured cost printed — fetch calls **and LLM tokens**, not just calls

### Phase 3 — API surface

- [x] Clerk shared-secret middleware + user upsert — ~~was "not in this repo"~~ built here now (`internal/auth`, constant-time compare + upsert); live e2e exercised the full proxy-header contract
- [x] `POST /v1/validations` + worker (in-process per PRD v3.1 §7)
- [x] `GET /v1/validations/{id}` status polling
- [x] `GET /v1/validations/{id}/report` (public)
- [x] Tier gating + spend circuit breaker — daily 429 and 503-at-ceiling both exercised live

**Live e2e (2026-09-15):** "AI study planner for university students" → Moderate demand signal, 34 discussions, 8/8 shallow budget, `partial: true` on budget exhaustion, complete in ~85s including one 61s LLM rate-limit cooldown. Two real defects found and fixed. Details in `docs/design/phase-2-3/design.md` §14.

### Phase 4 — Frontend

- [ ] Landing page
- [ ] Clerk sign-in + server-side proxy
- [ ] Public report pages (Next.js SSR, SEO)
- [ ] Dashboard

### Phase 5 — Monetization & extras

- [x] Polar.sh checkout + webhook handler — Standard Webhooks signature verification (both Polar secret schemes: raw `whsec_` and legacy base64), insert-first idempotency on `webhook_events`, customer→user linking by id then email. Checkout URL composed from env config; swapping in Polar's REST create-checkout-session is isolated to one handler. **Live-smoked with locally signed test deliveries** (no Polar account needed).
- [x] Re-validation with delta (uses `sort: new` + `time` window) — parent queries/subreddits reused verbatim (no new LLM expansion), coarsest-enum window + local `createdAt` filter per §4.5 fallback, delta doc on the child row, consumes a monthly quota slot. Pro/Team only.
- [x] Comparison view — server-side diff over stored summaries (no LLM): demand rank, spending, pain; axis winners as the frontend mock's `validation_a`/`validation_b` literals; persisted in `comparisons`. **Fixture-only phase: zero FetchLayer/LLM calls** — everything above is proven with fake sources, scripted LLM doubles, locally signed webhook fixtures, and a docker-Postgres smoke.

### Future (Phase 6+)

- [ ] PDF export
- [ ] Email notifications
- [ ] Webhook API access
- [ ] Reddit monitoring (`/community-posts` on a schedule)
- [ ] **Multi-source validation** — FetchLayer already covers Twitter/X, YouTube comments, Trustpilot, App Store and Play reviews on the same key and the same response shape. This went from "a whole new integration each" to "a new `Source` impl each". Strong Phase 6 candidate.
- [ ] Team workspaces
- [ ] Custom subreddits

## 10. Cost Model

| Item | Cost |
|---|---|
| Render (backend) | $0/mo |
| Neon Postgres | $0/mo |
| Vercel (frontend) | $0/mo |
| Clerk | $0/mo |
| Polar.sh | $0/mo |
| MiMo 2.5 (all LLM calls) | target ≤ $0.02/validation — **unmeasured** |
| **FetchLayer — shallow (8 calls)** | **~$0.016/validation** |
| **FetchLayer — deep (20 calls)** | **~$0.040/validation** |
| **Total per shallow validation** | **≤ ~$0.036 at target** |
| **Total per deep validation** | **≤ ~$0.060 at target** |

### FetchLayer plan progression

| Stage | Plan | Effective cost/call | Validations/mo |
|---|---|---|---|
| Launch | PAYG ($1.99/1k) | $0.00199 | any — pay as used |
| ~600+/mo | Starter $25/mo (15k) | $0.00167 | ~750 deep |
| ~1,700+/mo | Builder $50/mo (35k) | $0.00143 | ~1,750 deep |
| ~3,700+/mo | Pro $100/mo (75k) | $0.00133 | ~3,750 deep |

Start on PAYG. Credits never expire, so there's no reason to buy a subscription before volume justifies it.

### Unit economics

| | Old (v2.1) | New (v3.0) |
|---|---|---|
| Free user (3/day, deep) | $0.27/mo | **$4.41/mo** ← unsustainable |
| Free user (1/day, shallow) | — | **$0.75/mo** ← the fix |
| Pro, unlimited | 97% margin | **negative past ~184/mo** |
| Pro, 100/mo cap, deep | — | $4.90 cost on $9 revenue → **46% margin** |
| Team, 400/mo cap, deep | — | $19.60 cost on $29 revenue → **32% margin** |

**Read this row carefully:** the v2.1 model assumed Reddit data was free, which made "3/day free, unlimited Pro" costless. It isn't anymore. At 3/day deep, 1,000 free users who never convert cost $4,410/mo. The free tier must be 1/day and shallow, or it is a growth channel that bankrupts the product.

Margins tighten further if `pages` turns out to be metered (see §5) or if the LLM cost target is missed — the LLM rows above are targets, not measurements. That's why Phase 0 asks about `pages` and Phase 2 measures LLM tokens per validation.

## 11. Success Metrics

**North Star:** Validations completed per week

**Supporting:** Report views, share rate, free→paid conversion, dashboard retention, re-validation rate

**Cost metrics (now first-class, not anti-metrics):**
- Fetch calls per validation (target: ≤8 shallow, ≤20 deep)
- Cache hit rate (target: >20% within 30 days)
- Cost per completed validation
- Monthly FetchLayer spend vs. subscription revenue

**Anti-metrics:** `blocked: true` rate, FetchLayer error rate, budget-exhausted validations, LLM cost creep, report quality complaints

## 12. Risks & Mitigations

| Risk | Impact | Mitigation |
|---|---|---|
| **Fetch cost per validation** | **High** | Hard call budget in code, tier-scoped depth, 24h cache, monthly spend circuit breaker |
| **`pages` turns out to be metered** | **High** | Verify in Phase 0 before pricing is public; deep budget falls back to 10 calls if so |
| **FetchLayer single-vendor dependency** | **High** | `Source` interface keeps the swap cheap; HootCodes LTD is a small EU company — don't build anything that can't survive them disappearing |
| `blocked: true` responses | Medium | Detect explicitly, retry once, degrade to partial report, track rate as an anti-metric |
| FetchLayer price change | Medium | PAYG credits never expire — buy a buffer; budget is config, not code |
| Abuse of Pro "unlimited" | Medium | Replaced with fair-use caps + circuit breaker |
| **Shared secret leaked → forged `X-User-Id` quota bypass** | **High** | Monthly ceiling is the sole global backstop (§7); user-upsert spike alert; secret rotation runbook; JWT/JWKS session verification in Phase 6 |
| MiMo 2.5 reliability | Medium | Fallback to other OpenAI-compatible providers |
| Niche ideas low signal | Medium | Honest "limited data" reports, now backed by real `memberCount` |
| Report quality | High | Raw evidence first, AI summary second |
| Clerk/Polar downtime | Low | Reports still public, queue retries |
| ~~Reddit API changes~~ | ~~High~~ | Now FetchLayer's problem — this is a large part of what we're paying for |

---

## Appendix A — Open Questions for FetchLayer

Send before Phase 1:

1. Is the `pages` parameter metered, or is one API call one credit regardless of pages scraped?
2. Are responses with `blocked: true` billed?
3. What is the practical concurrency ceiling? "∞ req/min" is marketing — what actually happens at 20 concurrent?
4. What is the maximum usable `limit` on `/search-comments`?
5. Are `/search` and `/search-comments` subject to Reddit's own ~250-result search ceiling?
6. SLA or credit policy for extended downtime?
7. Does the `time` filter accept a custom range (needed for re-validation windows), or only enums like `year`/`month`? — **blocking for Phase 5**, fallback decided in §4.5

## Appendix B — Example Calls

```bash
# Primary evidence source
curl -X POST https://api.fetchlayer.dev/reddit/search-comments \
  -H "Authorization: Bearer $FETCHLAYER_API_KEY" \
  -H "Content-Type: application/json" \
  -d '{
    "query": "bookkeeping software too expensive",
    "sort": "relevance",
    "time": "year",
    "limit": 100,
    "pages": 3
  }'

# Ground the LLM's subreddit guesses
curl -X POST https://api.fetchlayer.dev/reddit/search-communities \
  -H "Authorization: Bearer $FETCHLAYER_API_KEY" \
  -H "Content-Type: application/json" \
  -d '{ "query": "small business accounting", "limit": 25 }'

# Deep-dive on a high-signal thread
curl -X POST https://api.fetchlayer.dev/reddit/post \
  -H "Authorization: Bearer $FETCHLAYER_API_KEY" \
  -H "Content-Type: application/json" \
  -d '{ "url": "https://www.reddit.com/r/smallbusiness/comments/.../", "pages": 3, "depth": 4 }'
```
