# Phase 5 — Monetization & Extras (Polar, Re-validation, Comparison)

> **Status:** In progress on `feat/phase-5-monetization-extras`

## 1. Executive summary

Phase 2+3 made an idea become a report; nothing earns money or revisits old evidence yet. Phase 5 adds the three PRD §9 Phase 5 items: Polar.sh checkout + webhook (the subscription state every gate reads), re-validation with delta (re-run an old validation's queries for new discussions, store a delta document), and the comparison view (two completed validations, structured diff, persisted). **Verification is fixture-only**: per the operator's instruction, no FetchLayer or LLM call happens in this phase — evidence comes from seeded rows and signed-webhook fixtures; the pipeline itself runs with a fake source/LLM in tests, exactly like CI.

## 2. Context and scope

Builds on merged Phase 2+3 (`main`). In scope: subscription tiers + gates, Polar webhook receiver, checkout URL stub, `POST /v1/validations/{id}/revalidate`, `POST /v1/compare`. Out of scope: real Polar API integration (checkout session creation via Polar REST — needs a live account; we generate the hosted-checkout URL from env config and document the swap point), API access (Phase 6), PDF export, monitoring.

## 3. Decisions

- **Frontend `types.ts` is the contract again.** `ComparisonRequest`/`ComparisonResponse`/`ValidationSummary`/`ComparisonDiff` are mirrored field-for-field in Go.
- **Subscription is read from `users.subscription`** (`free`|`pro`|`team`); only the webhook writes it. Gates: free = 1/day shallow; pro = 100/mo deep; team = 400/mo deep. Monthly quota counts validations this calendar month (re-validations consume a slot per PRD §4.5).
- **Webhook security**: Standard Webhooks scheme — HMAC-SHA256 of `{id}.{timestamp}.{body}`, headers `webhook-id`/`webhook-timestamp`/`webhook-signature`, constant-time compare, ±5min timestamp tolerance, replay cache on `webhook-id` (unique index). **Two secret schemes tried in order** (per Polar docs): raw `whsec_…` (Standard Webhooks) then base64-of-whole-string (legacy Polar HMAC). 403 on any failure; 202 + idempotent handling on success. Unknown event types are logged and accepted.
- **Idempotency is DB-enforced**: migration 003 adds `webhook_events(id TEXT PK, received_at)`; duplicate delivery → 202 no-op.
- **Re-validation** reuses the parent's stored queries/subreddits verbatim (no new LLM expansion — cheaper and deterministic), injects `sort=new` and the coarsest `time` enum covering the gap (PRD §4.5 fallback), filters locally by `createdAt > parent.created_at`, and writes a delta doc `{new_discussions, new_clusters, demand_signal_changed, previous, current}` into `validations.delta`. Consumes a monthly slot; child carries `parent_id`, depth from tier.
- **Comparison** is computed server-side from stored summaries (no LLM): demand-signal rank, spending count, pain count → `stronger_demand`/`more_spending`/`more_pain`/`overall_winner` + a templated `summary`. Both validations must be `completed` and owned by the caller (foreign → 404). Persisted in `comparisons`.
- **Tier change on downgrade** never deletes data; only gates tighten.

## 4. Invariants

- INV-8: A webhook that fails signature verification is 403'd before any state change; body is never parsed for handling before verification.
- INV-9: Webhook handling is idempotent by `webhook-id`; replays are 202 no-ops.
- INV-10: Only completed validations with non-empty summaries appear in comparisons or as re-validation targets' outputs; foreign IDs 404.
- INV-11: Re-validation consumes a monthly quota slot and never bypasses the tier budget (depth from tier).

## 5. Acceptance criteria

- AC-1: Table-driven signature tests: valid (both secret schemes), tampered body, stale timestamp, replayed id, missing headers → correct 202/403 outcomes.
- AC-2: Webhook events transition `users.subscription` (and record `polar_customer_id`) exactly once per delivery; replays don't double-apply.
- AC-3: Handler tests prove 429 monthly gating for pro (100/mo), 403 tier gating on revalidation for free users, deep depth for paid tiers.
- AC-4: Re-validation test with a fake source proves: parent queries reused, `sort=new` injected, delta doc written with new-vs-old counts, demand_signal_changed correct.
- AC-5: Compare test proves the exact `types.ts` shape and that a non-completed validation 409s (a foreign one 404s).
- AC-6: Fixture-only local smoke: migrations on docker Postgres, webhook delivery replayed via psql-seeded signed fixture... (replaced by httptest-level smoke; no live services).

## 6. Risks

- Checkout URL is config-composed, not a real Polar checkout session — swapping in the Polar REST call later is isolated to `internal/billing/checkout.go` and documented there.
- Legacy-vs-new secret scheme detection is by trying both keys — one wasted HMAC per delivery in the legacy case, negligible.
- Local-time dependence in timestamp tolerance — tolerance window (5 min) is generous relative to clock skew.
