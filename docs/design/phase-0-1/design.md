# Phase 0 + 1 — FetchLayer Spike and Go Data Layer

> **Status:** Implemented on `feat/phase-0-1-data-layer`

## 1. Executive summary

Grabistack's whole product depends on one unverified assumption: that FetchLayer's Reddit endpoints return comment-level evidence good enough to build reports on, at the cost the PRD assumes. Phase 0 tests that assumption with a small CLI that hand-runs the five core endpoints and saves real responses as fixtures. Phase 1 builds the data layer on top of what the spike proves: a Go module, a vendor-agnostic `internal/reddit` package (one `Source` interface, one FetchLayer implementation), the Postgres schema from PRD §5 as goose migrations with sqlc codegen, and a bootable server entrypoint with a health check. The downside of this shape: the spike spends a handful of free-tier credits and the data layer is code-complete but unproven against a real database in CI (no Neon instance available there).

## 2. Context and scope

Current state: PRD v3.1 and the Next.js frontend exist; no Go code does. This change adds the first backend code and nothing else — no LLM client, no pipeline, no budget/cache (Phase 2), no HTTP API surface beyond `/healthz` (Phase 3). Boundary: `internal/reddit` owns all vendor I/O; the database layer owns persistence; neither knows about the other.

## 3. System context

```
cmd/spike ──────────▶ internal/reddit ──▶ api.fetchlayer.dev (live, spike only)
cmd/server ──▶ adapters/postgresql ──▶ Neon Postgres (when DATABASE_URL is set)
                      (goose migrations, sqlc queries)
```

`internal/reddit` is named after the domain, not the vendor (PRD §5). The `Source` interface is the seam a second provider would implement; per the PRD, no registry and no second implementation until one exists.

## 4. Proposed design

### How it works

Spike: `go run ./cmd/spike -idea "AI bookkeeping for Nigerian SMEs" -out internal/reddit/testdata` runs `/search-communities` (1), `/search-comments` ×2, `/search` ×1, `/community-details` ×1 — five calls, roughly $0.01 of PAYG credits, inside the 30-call free tier. Each raw response body is saved verbatim as a JSON fixture. Those fixtures drive the table-driven tests, so CI exercises the real response shapes with zero network.

Server: `go run ./cmd/server` loads env, opens a pgx pool, runs embedded goose migrations up, and serves `GET /healthz` on `$PORT` (default 8080). Without `DATABASE_URL` it exits nonzero with a clear message.

### Components and responsibilities

- `internal/reddit` — owns vendor I/O, DTO mapping, blocked-detection, retry/backoff, `ErrUnauthorized`. Does not own persistence, budgets, caching, or rate limiting (Phase 2 concerns).
- `internal/adapters/postgresql` — owns schema migrations and generated queries. Does not own vendor types.
- `cmd/spike`, `cmd/server` — thin wiring only.

### Decisions

- **sqlc as a `go.mod` tool directive** (`go tool sqlc generate`), not a global install: reproducible for any contributor, versioned with the repo.
- **goose as a library with embedded migrations** (not the standalone binary): the server migrates itself on boot, which is what a single-process Render deployment needs.
- **`blocked` is a result, not an error** (PRD §8): a 200 with `blocked: true` maps to a domain result carrying `Blocked`/`BlockReason`; only transport/auth failures are errors. `ErrUnauthorized` (401) is deliberately distinct so callers fail fast instead of retrying a dead key.
- **Retry policy: two attempts with backoff on 5xx/timeout only.** 401 fails immediately; 4xx other than 401 surfaces as an error without retry (client bug, not transient).
- **Fixtures committed verbatim**, including diagnostic fields (`transport`, `scrapedAt`), so tests assert on reality rather than an idealized schema.

## 5. Invariants and requirements

### Invariants

- INV-1: `Source` methods never return vendor DTOs — domain types only.
- INV-2: A `blocked: true` 200 response never surfaces as a Go error; `Blocked` is set on the returned result.
- INV-3: 401 always maps to `ErrUnauthorized`; no retry is attempted for it.
- INV-4: Tests make zero network calls; all wire behavior comes from fixtures or `httptest`.
- INV-5: Migrations are additive and embedded; the server applies them idempotently on boot.

### Requirements

- `go build ./...`, `go vet ./...`, `go test ./...` clean with no network or DB present.
- `reddit_comments.post_id` is nullable (PRD: `/search-comments` returns no parent post ID).

## 6. Interfaces and data

- `Source` interface: `Search`, `SearchComments`, `SearchCommunities`, `CommunityDetails`, `PostThread` — request structs in, result structs out.
- Schema: PRD §5 verbatim — `users`, `validations`, `reddit_posts`, `reddit_comments`, `fetch_cache`, `fetch_usage`, `comparisons`, `report_views` plus indexes, split as `001_initial.sql` (core tables) and `002_fetchlayer_shape.sql` (FetchLayer-era shape notes: nullable `post_id`, absolute permalinks, bare IDs).
- Naming and identity: internal `users.id` is a generated TEXT UUID; `clerk_id` unique; all FKs reference internal IDs.

## 7. Failure behavior and lifecycle

- Spike: any endpoint failure aborts that fetch but not the run; each fixture is written only on success.
- Server boot: missing `DATABASE_URL` → exit with message; unreachable DB → exit after pool ping fails; migration failure → exit nonzero (never serve half-migrated).
- Client: 5xx/timeout retried once with backoff, then returned as error; single call failure never takes down a batch caller (callers decide, per PRD §8).
- Shutdown: `SIGINT`/`SIGTERM` cancels the server context; pool closes.

## 8. Security, privacy, and operations

- The FetchLayer key enters only via `FETCHLAYER_API_KEY` env; it is never logged, never written into fixtures (spike redacts nothing because responses contain no credentials, but the request key stays in env).
- `API_SHARED_SECRET` is unused in this phase (no auth surface yet) — documented so nobody wires it into the spike.
- Shared limits: FetchLayer free tier is 30 calls; the spike's five-call budget is enforced by its own sequence, not by code, and the spike is not part of CI.

## 9. Acceptance criteria

- AC-1: `go test ./internal/reddit/...` passes using only committed fixtures (INV-4).
- AC-2: A fixture response with `blocked: true` maps to a result with `Blocked=true` and no error (INV-2).
- AC-3: An `httptest` 401 maps to `ErrUnauthorized` with no retry (INV-3).
- AC-4: `goose` validates and applies both migrations in order against a scratch Postgres; `sqlc generate` is clean and checked in.
- AC-5: `cmd/server` boots against a `DATABASE_URL` and answers `/healthz` with 200.

## 10. Test approach

- Table-driven client tests over `internal/reddit/testdata/*.json` fixtures: happy path, blocked, and shape-edge cases (null numeric fields, missing `parentPost*`).
- `httptest` servers for 401 (retry-count assertion), 500-then-200 (backoff path), and timeout.
- AC-4/AC-5 need a live Postgres: executed locally during this phase, skipped in CI, noted in the PR.

## 11. Risks and tradeoffs

- Evidence quality may be poor → Phase 0's stated gate; spike findings recorded in §12 of this doc; if the gate fails, Phase 2 must not start.
- Fixtures drift from live API if FetchLayer changes shape → re-run spike; fixtures are the canary.
- No DB in CI → migration/sqlc correctness rests on local verification this phase.

## 12. Spike findings

Live run against the real API (idea: "AI bookkeeping for Nigerian SMEs", 7 calls total, no `blocked` responses observed):

- **`/search` post evidence is strong.** Top hits include "Is there an AI bookkeeping tool that actually works?" and "I got tired of the $20/month struggle for AI tools" — exactly the demand signal the product sells. The evidence-quality gate (PRD §9 Phase 0) passes on post search.
- **`/search-comments` is noisy and query-sensitive.** A literal-idea query ("AI bookkeeping for Nigerian SMEs") returned 0 items; the broad keyword "bookkeeping" returned 29. Top comment hits are loose matches (r/todayilearned, r/AITAH). Comment search alone is not evidence — the Phase 2 scorer is load-bearing, and LLM query expansion must produce broad keyword queries, not literal idea phrasing.
- **`pages: 3` returned 29 comments (~10/page), not ~300.** The PRD's "10-30x evidence per call" hope from the `pages` lever does not hold at these settings; cost per validation is unchanged (billing is per call), but expected evidence volume per deep run is 3-10x lower than §5 assumed. Appendices A Q1/Q4 remain open with FetchLayer; query count per run may need to rise.
- **`/search-communities` returned 10 items with `limit: 25`** in both runs — a practical ceiling lower than requested. Grounding works (returned real, relevant communities) but candidate lists are shorter than the PRD's "10-15" assumption.
- **Identical queries return different communities across runs** — confirms the API is live/uncached end to end, and that the 24h fetch cache (Phase 2) is a real cost control.
- **`/community-details` delivers the niche verdict signal:** r/nairobitechies = 44,413 members / 2,356 active.
- **Latency:** 3-6s per call at `pages: 3`; the PRD's 6-concurrent/12-15s fetch window stays plausible.
- Spike bugs found and fixed in `cmd/spike` (see commit "fix: spike walks calls by index"): appended calls after a `range` loop never ran, and the literal-idea comment query wasted a call.

## 13. Out of scope

budget.go, fetch_cache, LLM client, pipeline orchestration, scorer/report, auth middleware, API surface, re-validation, billing (Phases 2/3/5).
