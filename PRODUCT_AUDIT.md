# PRODUCT_AUDIT — Grabistack

**Date:** September 15, 2026 · **Scope:** the implemented product (Go API + Next.js app) as of the `feat/product-alignment` branch. Every finding is grounded in a specific file or flow; generic best-practice noise is excluded. Priorities: **P0** = fix before telling more people, **P1** = this month, **P2** = next cycle, **P3** = nice to have.

---

## A. Product

### A1. Demo-mode validation is a dead end for the user — **P0**
**Location:** `web/src/lib/api.ts` `createValidation` fallback, `web/src/app/validations/[id]/page.tsx`.
**Problem:** In demo mode a submitted validation gets a phantom id (`val_<timestamp>_…`) and the status page simulates progress, then lands on a "completed" state whose report is the seeded study-planner document — regardless of the idea entered. A visitor who takes the core action in a demo deployment receives fabricated success and no follow-up. The same phantom id is bookmarked and broken forever after.
**Why it matters:** The first-run experience is the product's whole pitch. Fake success destroys trust precisely at the moment of highest intent, and it inflates the builder's own sense that the funnel works.
**Recommendation:** In demo mode, be honest: after the simulated run, show "This is a demo — sign up to run this idea for real" with the seeded example report linked as *an example of what you'll get* (clearly labeled), not as *your result*. Never mint phantom ids that look real.
**Priority:** P0.

### A2. No activation loop between "ran one validation" and "understood the value" — **P1**
**Location:** `/new` success → `/validations/{id}` → report.
**Problem:** After the run completes the status page offers the report link, but there is no guided next step: no prompt to re-validate, no nudge toward compare, no "share this report" action with a copyable URL. The share loop — the product's viral engine per the PRD — is manual URL editing.
**Why it matters:** Activation and retention both hinge on the second action. Share friction suppresses the public-report growth channel that the whole pricing model leans on (free reports are the top of funnel).
**Recommendation:** On completion, show a completion card: "Copy report link" (clipboard button), "Compare with another idea", "Re-validate in a week" (Pro CTA), and the report itself.
**Priority:** P1.

### A3. Compare is the stickiest feature and it is invisible — **P1**
**Location:** `/compare`, `NavBar.tsx`, dashboard.
**Problem:** Compare now works publicly with seeded data (good), but nothing surfaces it at the moment of relevance. The dashboard row actions never mention compare; the report page doesn't cross-link it; the nav label "Compare" carries no explanation.
**Why it matters:** Comparison is a Pro feature and the strongest rationale to upgrade past free; burying it starves the paid tier's best hook.
**Recommendation:** On every completed report, add "Compare this idea" prefilled as Idea A; in the dashboard, allow multi-select → compare. On `/compare` (signed-out), show what Pro adds (history, re-validation).
**Priority:** P1.

### A4. Free-tier wall is described in plan language, not user language — **P1**
**Location:** `internal/validations/handler.go` 429 messages, `/dashboard` copy, `/pricing`.
**Problem:** "You've used today's free validation. Upgrade to Pro for 100/month — see /pricing." is accurate but dead-ends the user: no auto-resume context ("resets at midnight"), no alternative action ("compare your two existing validations" — free), no idea-length guidance. The free quota is 1/day, so the wall is hit immediately after the first successful run.
**Why it matters:** The quota wall is the conversion moment. A dead end converts at near zero; a guided wall converts meaningfully.
**Recommendation:** Rework the 429 response content (server) and the status page rendering (client) to include: when the quota resets, what's still free (compare, report sharing), and one-click Pro.
**Priority:** P1.

### A5. Error and empty states are thin — **P2**
**Location:** `web/src/app/validations/[id]/page.tsx` (failed render), dashboard error handling.
**Problem:** Failed runs show the generic error string with no recovery path ("Something went wrong…" — correct for security, but the UI adds no retry CTA, no explanation of common causes, no contact point). Dashboard fetch failures render as an empty list in some paths (indistinguishable from "no validations").
**Why it matters:** Failed pipelines are common (LLM 429s, rate limits). A failed run with a one-click "try again" preserves trust; a silent empty list reads as data loss.
**Recommendation:** Add retry (calls `POST /revalidate`-style re-run), a "common reasons" expandable, and distinct empty vs error states on the dashboard.
**Priority:** P2.

### A6. Trust signals on public reports are missing — **P2**
**Location:** `/reports/[id]/page.tsx`.
**Problem:** The report says "Evidence from Reddit · No auth required" but never explains *when* the data was captured relative to now, that comments are quoted verbatim with scores at capture time (the fine print exists at the bottom only), or how to report a misquote. AI summary is presented in the same visual weight as raw evidence.
**Why it matters:** Public reports are shared to strangers (Twitter, HN). Trust mechanics — capture date prominence, "AI-generated summary, human-readable quotes" labeling — are what make the artifact credible when the founder isn't there to explain it.
**Recommendation:** Prominent capture-date chip; explicit "Summary by AI, evidence verbatim" label on the summary card; a small "report this content" mailto.
**Priority:** P2.

### A7. Onboarding has no idea-quality guidance — **P3**
**Location:** `/new` page.
**Problem:** The form validates length only. New founders submit vague ideas ("an app for students") and get weak evidence, then blame the tool. The `context` field — which measurably changes evidence quality (the live e2e scored 93 comments with context vs 0 without for the same idea) — has no explanation of its value.
**Why it matters:** First-report quality is the strongest predictor of conversion; garbage-in is the top self-inflicted failure.
**Recommendation:** Inline examples and a one-line explainer on the context field ("Which industry, audience, or wedge? This sharpens the Reddit search."); optionally a pre-flight LLM "sharpen this idea" suggestion.
**Priority:** P3.

### A8. Demo experience lacks an exit signpost to the real product — **P3**
**Location:** demo-mode deployment behavior overall.
**Problem:** Demo mode renders a fully-functional-looking app (including pricing CTAs pointing at sign-up flows that work only with Clerk configured). Nothing tells a visitor "this deployment is a demo."
**Why it matters:** Whether the demo deployment is for investors or users, ambiguity about what is real undermines both audiences.
**Recommendation:** A persistent "Demo mode — data is example data" banner when `isDemoMode()` is true.
**Priority:** P3.

---

## B. Security

Prior context: this audit follows the security remediation pass (fail-closed auth, atomic quotas, rate limiting, security headers — see `docs/review/security-audit.md` for what was fixed and what is deferred). Findings below are **new or residual** items, inspected in code.

### B1. Demo-mode client fallback masks API failures as mock data — **P1 (residual L-4)**
**Location:** `web/src/lib/api.ts` — `getDashboard` (`catch → mockDashboard`), `createComparison` (`catch → mockComparison`), `getMe` (`catch → mockMe`).
**Problem:** These functions catch *all* errors — including `ApiError` (a 500 from the real API, or an auth failure) — and return seeded data. A signed-in user with a working session whose API is down sees a healthy-looking dashboard of fake validations; `createComparison` silently shows the seeded verdict for real ideas after a server error. `getPublicReport` is correctly strict (only demo mode + the seeded namespace); these three are not.
**Impact:** Users make decisions on fabricated state; support gets "my dashboard shows validations I never ran."
**Fix:** Mirror `getPublicReport`'s discipline: fall back to mock data only when `isDemoMode()` is true (checked *before* the request); otherwise rethrow. Optionally distinguish `ApiUnavailableError` (offline → stale-data banner) from `ApiError` (server rejection → surface it).
**Severity:** Medium-high (data integrity, not a breach).

### B2. `checkout-url` endpoint is unauthenticated and unbudgeted — **P2**
**Location:** `internal/billing/handler.go` `Register` (public route group), `checkoutURL`.
**Problem:** `GET /v1/billing/checkout-url` sits outside the auth middleware (it's mounted beside the webhook). It leaks no secrets — it composes a URL from env config — but it is an open, unmetered endpoint, and its output reveals configured product ids. It also cannot personalize the checkout email.
**Impact:** Minor information disclosure; scrapers can poll it; inconsistency with every other non-webhook endpoint.
**Fix:** Move it inside the authenticated group (it's only called by signed-in users from `/pricing`), or accept it as public-by-design and document that decision at the mount point.
**Severity:** Low.

### B3. Third-party permalinks rendered as `href` without scheme validation — **P2 (residual L-3)**
**Location:** `web/src/components/evidence.tsx` (`EvidenceItem` anchor).
**Problem:** `comment.permalink` comes from upstream provider data (via the pipeline) and is rendered into an anchor with no scheme check. React 19 blocks `javascript:` URLs and `rel="noopener noreferrer"` is set, but a malformed or non-`https` value (e.g. data-URL variants, future provider changes) would render as-is.
**Impact:** Defense-in-depth gap on a *public* page (the highest-visibility XSS-adjacent surface).
**Fix:** Validate at render: render the anchor only when `permalink.startsWith("https://")`; otherwise render plain text. One line, plus a fixture-level assertion when comments are stored.
**Severity:** Low (defense-in-depth).

### B4. Rate limiting is per-user; unauthenticated abuse of public endpoints is throttled only at the edge you haven't deployed yet — **P2**
**Location:** `internal/validations/ratelimit.go` (mounted on private group only); public report route has none; proxy edge has none.
**Problem:** The public report endpoint (`GET /v1/validations/{id}/report`) and the billing webhook are unmetered in the Go layer. The report route is SSR-fetched on every page view (`revalidate = 3600` bounds it, but a warm cache miss per id is one DB hit + full JSON). A scraper enumerating report ids adds unbounded DB load; a webhook flood costs signature verification (HMAC over up to 1MB) per request.
**Impact:** Cheap DoS amplifier against the free tier's most public surface.
**Fix:** Per-IP token bucket (same `RateLimiter`, keyed by remote IP once `TRUST_PROXY` is correctly set) on the public report route and the webhook; per-id result caching in Go for reports.
**Severity:** Medium (availability).

### B5. Subscription tier is resolved per-request from the DB via header identity; a stale session keeps stale entitlements — **P3**
**Location:** `internal/auth/middleware.go` → `UpsertUser` returning `Subscription`.
**Problem:** Entitlements are correct per-request (good), but the *email* used for upsert comes from the Clerk session's first email address; a user who changes their Clerk primary email gets a new users.email value on next request — and the Polar webhook's email fallback may then match a different (or no) row for future purchases. Not exploitable by third parties, but it can misroute *legitimate* upgrades.
**Impact:** Support burden; mislinked purchases in an edge case.
**Fix:** Have the webhook prefer `polar_customer_id` written at checkout time (pass the user id into the checkout URL as a Polar metadata field), reducing reliance on the email fallback entirely.
**Severity:** Low.

### B6. Secret-bearing files remain in the local workspace — **P0 (owner action, unchanged)**
**Location:** `.env`, `web/.env.local`, `opencode.json` (gitignored, verified untracked).
**Problem:** Live Groq, Polar, FetchLayer, and Clerk credentials sit in plaintext. Local mitigations exist (gitignored, mandatory `API_SHARED_SECRET`), but nothing prevents leakage via workspace backups, tooling that reads `.env`, or screen shares.
**Impact:** Payable API spend; account takeover of Clerk/Polar consoles.
**Fix:** Rotate all four credentials, then move secrets to the deploy platform's env injection (Render/Vercel dashboards or a secret manager). This cannot be done from code — it is an owner action.
**Severity:** Critical until rotated; mitigated locally.

### B7. `X-User-Email` is injected but only the session user's *first* email — unverified addresses could reach the DB in Clerk misconfiguration — **P3**
**Location:** `web/src/app/api/v1/[...path]/route.ts` (`emailAddresses[0]`).
**Problem:** Clerk orders `emailAddresses` with the primary first in practice, but the code does not explicitly select the *verified primary* address (`user.primaryEmailId` → lookup verified). In a misconfigured Clerk instance an unverified address could be upserted — and B5's fallback relies on that address.
**Impact:** Marginal; belt-and-braces for the billing fallback chain.
**Fix:** Resolve the verified primary explicitly; skip injection when none is verified.
**Severity:** Low.

### B8. No dependency vulnerability scanning anywhere — **P2 (residual L-8)**
**Location:** no CI config in the repo; `npm audit` / `govulncheck` / `gosec` never run.
**Problem:** The frontend carries a large dependency tree (Clerk, Next 16, React 19); the Go module pulls pgx, chi. Nothing alerts on a published CVE in any of them.
**Impact:** Slow-burn supply-chain exposure with no detection.
**Fix:** Add a minimal CI workflow: `go vet`, `govulncheck ./...`, `gosec` (report-only), `npm audit --audit-level=high`, plus gitleaks on every push. One afternoon of work.
**Severity:** Medium (longitudinal).
