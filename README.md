# Grabistack

<!-- badges — placeholders, swap in your org/repo values -->
[![License](https://img.shields.io/badge/license-Add%20License-blue)](#license)
[![Build](https://img.shields.io/badge/build-CI-pending)](#contributing)
[![Release](https://img.shields.io/badge/release-v0.1.0-orange)](#)

Grabistack turns a SaaS idea into a public, evidence-backed report by searching real Reddit conversations for one question: **are people already living this problem, and are they trying to solve it?**

Every report ships the raw material — verbatim quotes, authors, subreddits, permalinks — so you can audit the conclusion yourself instead of trusting a number.

<!-- TODO: add a screenshot/GIF of a sample public report -->
![Sample public report](docs/screenshots/sample-report.png)

## Why Grabistack?

Most "idea validation" tools hand you a score: `7.4/10 — Strong demand`. Where did it come from? Which threads? Which users? You can't check, because there's nothing to check — the evidence was summarized away.

Grabistack inverts that. The report *is* the evidence:

- **Real quotes** from real threads, verbatim, with `author`, `subreddit`, `score`, and `permalink` attached to every item.
- **Categorized clusters** — Pain, Request, Spending, Awareness — ordered by signal strength (Spending leads: someone opening their wallet is the strongest demand signal).
- **Honest failure modes**. If the search budget turns up nothing, the report says so and tells you to broaden the idea. It never fabricates a "Limited signal, 6/10" to look complete.
- **Full disclosure of the search itself**: every query issued, every subreddit resolved, counts of fetched/scored/kept comments, and whether the run was partial (budget exhausted, provider blocked).

The LLM's job is narrow and auditable: expand queries, score relevance, and narrate over *fetched* evidence. It never invents quotes. Every claim in the summary traces back to a comment you can click.

## How It Works

The pipeline lives in `internal/validations/pipeline.go` and runs in-process on a fixed worker pool (no external job runner):

1. **Idea in → queued.** `POST /v1/validations` stores a `pending` row and enqueues a job on a bounded queue. The UI polls status; each stage transition is persisted as a step (`expanding_queries` → `resolving_communities` → `fetching_evidence` → `scoring` → `generating_report`).
2. **Query expansion + community grounding.** The LLM turns your idea into up to 12 search queries and candidate subreddits; candidate subs are then resolved against FetchLayer's `/search-communities` so only real, active communities are searched.
3. **Budgeted evidence fetch.** Comments and posts are pulled concurrently through a per-run API budget — **8 calls for `shallow` (free), 20 for `deep`** — with caching (cache hits don't spend budget), dedup by ID, and a monthly call circuit breaker. A blocked or exhausted fetch degrades the report to partial evidence; it never fails the run.
4. **Score → cluster → report.** A heuristic prefilter drops spam/junk and caps volume (default 400), the LLM scores relevance 1–5 and assigns a category in batches of 40, comments scoring ≥ 3 are kept, clustered by category, and narrated into a summary. The result is stored and served publicly at `GET /v1/validations/{id}/report` — no auth, no gate.

## Tech Stack

| Layer | What |
|---|---|
| Backend | Go 1.26, [chi](https://github.com/go-chi/chi), [pgx/v5](https://github.com/jackc/pgx), [goose](https://github.com/pressly/goose) migrations (auto-applied on boot), [sqlc](https://sqlc.dev) |
| Frontend | Next.js 16 (App Router), React 19, TypeScript 5, Tailwind CSS 4 |
| Auth | Clerk (leave keys unset to run in demo mode with mock data) |
| Database | PostgreSQL 16 (Docker locally, Neon in production) |
| Reddit data | [FetchLayer](https://fetchlayer.dev) Reddit API (Bearer key) |
| LLM | Any OpenAI-compatible `/chat/completions` endpoint (Groq, etc.) |
| Billing | Polar.sh (webhook + hosted checkout) |
| Deploy | Docker, Render (`render.yaml`), GitHub Actions keep-alive ping |

## Getting Started (Local Setup)

### Prerequisites

- **Go 1.26+** (per `go.mod`)
- **Node.js 20+** and npm
- **Docker** (for the local Postgres container)
- **API keys**: [FetchLayer](https://fetchlayer.dev) (free tier: 30 requests — enough for a spike), an LLM provider key, and optionally [Clerk](https://dashboard.clerk.com) (skip it to run the UI in demo mode)
- `sqlc` CLI — only needed if you change SQL queries (`make sqlc`)

### Environment variables

**Backend — `.env` (repo root)**

| Variable | Req. | Description | Where to get it |
|---|---|---|---|
| `DATABASE_URL` | ✅ | Postgres DSN. Migrations apply automatically on server boot. Local Docker value: `postgres://user:password@localhost:5433/grabistack?sslmode=disable` | `make db-up` prints it; Neon for hosted |
| `API_SHARED_SECRET` | ✅ | Shared secret the Next.js proxy sends as `X-API-Key`. Identity headers are only trusted when it matches. Generate: `openssl rand -base64 32` | You generate it — must match the web app's value |
| `FETCHLAYER_API_KEY` | ✅ | FetchLayer Reddit API Bearer key (`ss-...`) | [fetchlayer.dev](https://fetchlayer.dev) |
| `LLM_API_URL` | ✅ | OpenAI-compatible base URL, e.g. `https://api.groq.com/openai/v1` | Your LLM provider (Groq, OpenAI, …) |
| `LLM_API_KEY` | ✅ | LLM provider key | Your LLM provider |
| `LLM_MODEL` | ✅ | Model ID, e.g. `openai/gpt-oss-20b` | Your LLM provider |
| `LLM_REASONING_EFFORT` | ⬜ | e.g. `low` — keeps reasoning models from burning the completion budget on hidden CoT | — |
| `PORT` | ⬜ | HTTP port (default `8080`) | — |
| `FETCHLAYER_BASE_URL` | ⬜ | Default `https://api.fetchlayer.dev/reddit` | — |
| `FETCHLAYER_TIMEOUT` | ⬜ | Request timeout (default `20s`) | — |
| `FETCHLAYER_MONTHLY_CALL_CEILING` | ⬜ | Circuit breaker: hard monthly cap on FetchLayer calls | — |
| `PIPELINE_MAX_SCORED` | ⬜ | Heuristic prefilter cap before LLM scoring (default `400`) | — |
| `RATE_LIMIT_RPM` | ⬜ | Per-user rate limit on write routes (default `30`) | — |
| `TRUST_PROXY` | ⬜ | Set `1` only behind a trusted reverse proxy (honors `X-Forwarded-For`) | — |
| `POLAR_WEBHOOK_SECRET` | ⬜ | Polar webhook signature secret (billing) | [polar.sh](https://polar.sh) |
| `POLAR_CHECKOUT_BASE_URL` | ⬜ | Polar checkout base URL (billing) | polar.sh |
| `POLAR_PRODUCT_ID_PRO` / `POLAR_PRODUCT_ID_TEAM` | ⬜ | Product IDs for the Pro/Team tiers (billing) | polar.sh |

> `.env.example` doesn't include the `LLM_*` variables yet — the server **requires** them (`cmd/server/main.go` fails fast without them). Copy the table above into your `.env`.

**Web — `web/.env.local`**

| Variable | Req. | Description | Where to get it |
|---|---|---|---|
| `API_SHARED_SECRET` | ✅* | Must equal the backend's value; injected as `X-API-Key` by the `/api/v1` proxy | same as backend |
| `NEXT_PUBLIC_CLERK_PUBLISHABLE_KEY` | ⬜ | Clerk publishable key. **Leave both Clerk keys empty to run in demo mode** (mock data, no auth) | [dashboard.clerk.com](https://dashboard.clerk.com) |
| `CLERK_SECRET_KEY` | ⬜ | Clerk secret key (server-side only) | dashboard.clerk.com |
| `NEXT_PUBLIC_CLERK_SIGN_IN_URL` / `NEXT_PUBLIC_CLERK_SIGN_UP_URL` | ⬜ | Auth routes (defaults: `/sign-in`, `/sign-up`) | — |
| `NEXT_PUBLIC_CLERK_SIGN_IN_FALLBACK_REDIRECT_URL` / `NEXT_PUBLIC_CLERK_SIGN_UP_FALLBACK_REDIRECT_URL` | ⬜ | Post-auth redirect (default: `/dashboard`) | — |

\* Required for live mode; ignored in demo mode.

### Run it

```bash
# 1. Clone and install dependencies (Go modules + web node_modules)
git clone https://github.com/JeffreyOmoakah/grabistack-v3.git
cd grabistack-v3
make setup

# 2. Start Postgres 16 on localhost:5433
make db-up

# 3. Configure the backend
cp .env.example .env
#    fill in DATABASE_URL, API_SHARED_SECRET, FETCHLAYER_API_KEY, LLM_*
#    (see the tables above — LLM_* vars are required)

# 4. Start the Go API (migrations apply automatically on boot)
make run
# → server: listening on :8080

# 5. Configure the web app
cp web/.env.example web/.env.local
#    set API_SHARED_SECRET to the same value as the backend
#    leave Clerk keys empty for demo mode, or add your own

# 6. Start the Next.js dev server
make web-dev
# → http://localhost:3000
```

**Point the web app at your local backend.** The backend URL is intentionally hardcoded server-side (the browser never calls the Go API directly). To use your local server instead of the deployed instance, change `API_URL` in `web/src/app/api/v1/[...path]/route.ts` and `SERVER_API_URL` in `web/src/lib/api.ts` to `http://localhost:8080`.

Verify the backend:

```bash
curl localhost:8080/healthz   # {"status":"ok"}
```

### Useful commands

```bash
make help          # list all targets
make test          # go test ./...
make lint          # go vet ./... + web lint (next lint)
make e2e IDEA="AI bookkeeping for Nigerian SMEs"   # live end-to-end run with cost accounting
make db-shell      # psql into the app database
make db-reset      # drop and recreate the Postgres volume
make sqlc          # regenerate sqlc query code (after editing queries.sql)
```

`make e2e` runs one real validation outside the HTTP stack (Postgres → FetchLayer → LLM → stored summary) and prints fetch-call counts plus LLM token totals.

## Project Structure

```
cmd/
  server/          # Go API entrypoint: chi router, migrations-on-boot, worker pool
  e2e/             # live end-to-end runner with per-endpoint cost accounting
  spike/           # Phase 0 FetchLayer probe; captures raw JSON fixtures
internal/
  validations/     # the pipeline: stages, scoring, clustering, HTTP handlers,
                   #   store, prompts, rate limiter, compare/revalidate
  reddit/          # FetchLayer client, response cache, per-run budgets,
                   #   tracked source, testdata fixtures
  billing/         # Polar webhook verification + checkout URLs
  auth/            # shared-secret middleware (X-API-Key + identity headers)
  adapters/postgresql/
    migrations/    # goose SQL migrations (embedded, applied on boot)
    sqlc/          # generated typed query code
  httpx/           # security headers
pkg/llm/           # minimal OpenAI-compatible chat client (JSON mode, retries)
web/               # Next.js app
  src/app/         # routes: landing, /new, /dashboard, /reports/[id],
                   #   /validations/[id], /compare, /pricing, auth pages
  src/app/api/v1/  # server-side proxy: Clerk session → identity headers → Go API
  src/lib/         # typed API client, demo mode, shared types
docs/              # design docs (phases), architecture/security reviews
```

## Contributing

Contributions are welcome — bug reports, fixes, and focused PRs especially.

1. Fork and create a feature branch: `git checkout -b fix/thing`
2. Make your change; follow the existing style (no drive-by refactors)
3. If you touched SQL queries: edit `internal/adapters/postgresql/sqlc/queries.sql`, then run `make sqlc`
4. Run the checks:

   ```bash
   make test   # go test ./...
   make lint   # go vet ./... + next lint
   ```

5. Open a PR with a clear description of the problem and the approach

Behavior changes to the pipeline should include tests — `internal/validations` and `internal/reddit` both have table-driven tests and fixtures you can extend.

## License

[Add License] — no `LICENSE` file exists in the repo yet. Add one (MIT/Apache-2.0 recommended for this kind of tool) before publishing.
