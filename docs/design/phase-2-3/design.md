# Phase 2 + 3 — Validation Pipeline and API Surface

> **Status:** Implemented on `feat/phase-2-3-pipeline-api`; live end-to-end verified 2026-09-15 (see §14)

## 1. Executive summary

Phase 1 proved the data layer; nothing turns an idea into a report yet. This change builds the pipeline (budgeted FetchLayer evidence + LLM scoring/clustering) and the authenticated API surface the Next.js proxy already calls. One real case: a POST /v1/validations enqueues an in-process worker that expands the idea into broad keyword queries (the Phase 0 finding: literal phrasing returns zero comments), resolves real subreddits, fetches evidence under a hard call budget with a 24h cache, prefilters and LLM-scores comments, clusters them, and writes the report the public endpoint serves. The main downside: the LLM cost target from PRD v3.1 is now a measured number for the first time, and it may not match the target.

## 2. Context and scope

Builds on the merged Phase 0+1 data layer (`internal/reddit` Source, migrations, sqlc). Phase 2 scope: budget, cache, LLM client, pipeline, worker. Phase 3 scope: shared-secret auth middleware, POST /v1/validations with tier gating and the spend circuit breaker, status polling, public report, dashboard list, /me. Out of scope: re-validation delta, compare, billing (Phase 5).

## 3. System context

```
web proxy (X-API-Key + identity) ──▶ chi mux ──▶ auth middleware ──▶ handlers
                                                                    │ 202 enqueue
                                             in-process worker ◀────┘
                                               │ budget ▶ cache ▶ internal/reddit ▶ FetchLayer
                                               │ pkg/llm ▶ OpenAI-compatible endpoint
                                               ▼
                                    adapters/postgresql (sqlc)
```

The worker lives in the server process (PRD v3.1: Render free tier is one web service; no background jobs). Everything the browser sees must match `web/src/lib/types.ts` — that file is the API contract.

## 4. Proposed design

### How it works

POST /v1/validations: middleware constant-time-compares `X-API-Key`, upserts the user, resolves internal `users.id` onto the request context. The handler checks the daily quota (free: 1/day) and the monthly circuit breaker (non-cached fetch_usage vs FETCHLAYER_MONTHLY_CALL_CEILING), derives depth from tier, writes a pending validation, and returns 202 with `{id, status, report_url, eta_seconds, depth}`. The worker runs expanding_queries → resolving_communities → fetching_evidence → scoring → generating_report → complete, persisting `step` after each stage. GET /v1/validations/{id} returns status/step while processing, result + summary when complete. GET /v1/validations/{id}/report is public and shape-matched to PublicReport.

### Components and responsibilities

- `internal/reddit/budget.go` — owns the per-run call ceiling (shallow 8 / deep 20 per PRD §5) and spend accounting rows in fetch_usage. Does not know about tiers (handler translates tier → depth).
- `internal/reddit/cache.go` — owns request-hash cache lookup/store against fetch_cache. Does not own the budget.
- `pkg/llm` — owns OpenAI-compatible chat I/O, JSON-mode parsing, retry. Does not know about Reddit.
- `internal/validations` — owns orchestration: stage order, step persistence, prefilter, dedup, clustering. Depends on reddit.Source, cache, budget, llm. Does not own HTTP.
- `internal/auth` — owns the trust boundary: shared-secret gate + user sync. Does not own quotas.

### Decisions

- **Frontend types.ts is the contract** — response structs mirror it exactly (field names, step spellings) so the shipped UI works on day one; the PRD §5 contract sections are the same shapes.
- **Budget is a hard ceiling, not a target** (PRD §5): budget.go hands out call tokens; exhausted → pipeline finishes partial:true.
- **Heuristic prefilter before LLM scoring** (PRD v3.1 §5 step 4): length/promo/off-topic markers cap LLM-scored volume near 400 for a deep run; constant in config.
- **Broad keyword queries**: query-expansion prompt explicitly demands broad keywords, not literal idea phrasing (Phase 0 spike finding: literal phrasing → 0 comments).
- **Circuit breaker rejects with 503 "service at capacity"** (PRD v3.1 §7); counts non-cached fetch_usage rows this month; in-flight runs finish.
- **Depth → budget mapping** comes from the PRD call-budget table (8 / 20 total calls split by endpoint type).
- **The worker is in-process**; work enqueued between boot and shutdown runs via a bounded pool; a queue depth > 0 at shutdown is logged loudly (accepted v1 limitation).

## 5. Invariants and requirements

### Invariants

- INV-1: A validation never exceeds its tier call ceiling; cache hits do not consume the ceiling.
- INV-2: Every fetch_cache read/write is keyed by sha256(endpoint + canonical params) with a 24h TTL.
- INV-3: Auth handlers trust only the constant-time-compared X-API-Key; client-sent identity headers are never read.
- INV-4: All /v1/validations/{id} and compare-scoped reads filter by user_id; foreign IDs 404.
- INV-5: Step names written to validations.step are exactly the PipelineStep union in web/src/lib/types.ts.
- INV-6: A blocked:true fetch response is logged and counted, never treated as evidence.
- INV-7: LLM calls retry with backoff; a failed LLM stage marks the validation failed, never silently empty.

### Requirements

- POST /v1/validations returns 202 with CreateResponse{ id, status, report_url, eta_seconds, depth } (frontend contract).
- GET /v1/dashboard/validations returns ListResponse{ validations, total, page, per_page, total_pages }.
- GET /v1/validations/{id}/report returns PublicReport fields incl. evidence_clusters[].comments[] with body/author/subreddit/permalink/score.
- cmd/e2e runs one idea end to end and prints fetch calls AND LLM tokens (PRD v3.1 §9 Phase 2).

## 6. Interfaces and data

New env: FETCHLAYER_MONTHLY_CALL_CEILING (circuit breaker), LLM_API_URL/LLM_API_KEY/LLM_MODEL (OpenAI-compatible), PIPELINE_MAX_SCORED (prefilter cap, default 400). No schema changes: Phase 1 migrations already carry validations.step/queries/subreddits/result/summary, fetch_cache, fetch_usage. Result and summary are JSONB documents written by the pipeline.

## 7. Failure behavior and lifecycle

- Fetch call fails after retries → that query contributes nothing; pipeline continues with partial evidence (PRD §8).
- Budget exhausted mid-run → status completed with partial:true, honest report from what was gathered.
- LLM stage fails after retries → validation failed with error message; user sees failure, not an empty report (INV-7).
- Server shutdown: pool stops accepting work, in-flight validation runs to completion or its ctx cancels; queue depth logged.
- Startup: migrations run before the worker pool starts; ceiling/budget config validated at boot.

## 8. Security, privacy, and operations

- X-API-Key compared constant-time (subtle.ConstantTimeCompare); identity headers from the proxy only.
- Quota check (CountValidationsByUserToday) and circuit breaker (monthly fetch_usage count) run before enqueue; race between check and enqueue is accepted at v1 volume.
- LLM payloads contain Reddit comment text (public content) and the idea; no credentials in prompts. Keys live in env only.
- Shared limits: FetchLayer ceiling (env), LLM token budgets per request, worker pool size 4, DB pool 10.

## 9. Acceptance criteria

- AC-1: Unit tests prove budget handout stops at the ceiling and cache hits bypass it (INV-1, INV-2).
- AC-2: Pipeline test with fake Source+LLM walks all steps, writes step names from types.ts (INV-5), dedups comments, prefilters, and produces a PublicReport-shaped summary.
- AC-3: API contract tests assert exact field names of CreateResponse/StatusResponse/PublicReport/ListResponse/Me against the frontend contract.
- AC-4: Auth middleware test: wrong key → 401; right key → user upserted and internal id on context; client identity headers ignored (INV-3, INV-4).
- AC-5: DB-guarded live tests: migrations apply on a real Postgres; a validation row transitions pending → processing → completed.
- AC-6: cmd/e2e prints fetch calls and LLM tokens for one live run.

## 10. Test approach

Fakes for Source and LLM make pipeline tests deterministic; httptest proves middleware and handler contracts; DB-guarded tests skip unless DATABASE_URL answers, so CI stays green with zero network/DB while local runs with docker compose prove AC-5.

## 11. Risks and tradeoffs

- LLM cost unmeasured → e2e prints tokens; if cost exceeds the PRD v3.1 target, that is a finding for §10, not a silent overrun.
- gpt-oss-20b reasoning tokens eat completion budgets → generous max_tokens and non-JSON fallback parse.
- In-process worker dies with the process → accepted at v1; queue depth logged at shutdown.
- Prefilter tuning is guesswork until scored volume is observed → cap configurable via env.

## 12. Open questions

- ~~Does Groq's gpt-oss-20b honor response_format json_object?~~ **Answered live:** yes — once we actually send it (§14, defect 2 was ours, not theirs).
- Real FetchLayer evidence volume per deep run after the prefilter — shallow run scored 93 comments under 8 calls; deep-run volume still unmeasured. Feeds PRD §10 repricing. Non-blocking.

## 13. Out of scope

Re-validation + delta, compare endpoints, Polar billing, multi-seat/Team, PDF export, scheduled monitoring (Phase 5/6).

## 14. Live e2e findings (2026-09-15)

One real run through the full stack: dockerized Postgres on :5433, real FetchLayer key, Groq `openai/gpt-oss-20b`, idea "AI study planner for university students". Boot applied migrations (idempotent on re-boot, AC-5). Complete in ~85s.

**Result quality.** Demand signal **Moderate**, 34 discussions, clusters: pain 2 / request 16 / awareness 2, coherent key findings (students track assignments in spreadsheets/Notion; want calendar integration) and a grounded summary. The evidence→report loop works on the first try.

**Cost observance (INV-1).** Exactly 8 billed calls = the shallow ceiling: 1 `/search`, 1 `/search-communities`, 6 `/search-comments`; 0 cached, 0 blocked. Zero overspend. Run finished `partial: true` when the budget ran out mid-evidence — honest degradation, as designed.

**Two real defects caught and fixed (the point of running live):**

1. **429 was non-retryable.** Groq free tier caps gpt-oss-20b at 8000 tokens/minute; our scoring call arrived with most of the window already spent and failed the run. Fix: first 429 waits 61s (`rateLimitWait`, matches the per-minute window, test-overridable), retries once; a second 429 fails with a message that says the prompt likely exceeds the window. The successful run absorbed one 61s cooldown mid-scoring (~20s→85s total).
2. **JSON mode was never sent.** `wireRequest` carried `JSONMode` but `doOnce` never serialized `response_format`; the reasoning model returned empty content ("no opening brace") after spending the completion budget on hidden reasoning. Fix: `response_format: {type: json_object}` is actually sent, plus optional `LLM_REASONING_EFFORT` (set to `low`) for extraction tasks.

**Operational notes.** Free-tier Groq TPM is shared per organization: two concurrent validations will 429 each other — fine at v1 volume (worker pool 4, but one run at a time is realistic). The status payload's `result` carries `scored_total` (93 here) but not yet per-stage token counts server-side; `cmd/e2e` prints them (AC-6) but the server run above was driven through the API, so tokens for this run were not persisted. Sample report committed at `docs/design/phase-2-3/e2e-report-sample.json`.
