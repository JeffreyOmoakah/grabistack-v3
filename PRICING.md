# PRICING — Grabistack

**Date:** September 15, 2026 · **Status:** recommendation only. No pricing or payment behavior was changed in this pass; this document is analysis. Current implemented pricing (Free 1/day shallow · Pro $9/mo · Team $29/mo) is evaluated, not assumed optimal.

---

## 1. What the product actually costs to run (from the code)

Per-validation marginal cost, measured from the implemented pipeline:

| Component | Shallow (free tier) | Deep (paid tiers) |
|---|---|---|
| FetchLayer calls (hard ceiling in code) | 8 calls ≈ **$0.016** | 20 calls ≈ **$0.040** |
| LLM (Groq `openai/gpt-oss-20b`, tokens logged per run) | ~$0.001–0.005 | ~$0.002–0.010 |
| Infra share (Render/Vercel/Neon/Clerk free tiers) | ~$0 | ~$0 |
| **Total** | **≈ $0.017–0.021** | **≈ $0.042–0.050** |

Cost levers already in the code: request-hash cache (24h TTL, cache hits cost zero credits), heuristic prefilter bounding LLM-scored volume, monthly billed-call circuit breaker, atomic tier quotas.

**The dominant truth:** FetchLayer is ~90% of marginal cost, and the free tier is the only structurally expensive promise. A free user who hits their 1/day cap every day costs ~$0.55–0.65/mo. Everything else is rounding error until scale.

---

## 2. Recommended model: freemium subscription with fair-use caps (keep the shape, tune the numbers)

**Why subscription, not usage-based (for now):**
- The buyer is a founder deciding whether to *build* something — a $9 decision, not a metered API relationship. Predictability sells.
- Usage-based pricing on validations would make users ration their own research, which kills the habit loop the product needs (validate → compare → re-validate).
- Usage-based *backstop* already exists in code (the circuit breaker); that is where metering belongs operationally, not in the customer's face.

**When to revisit:** if average validations/user/month among paid accounts drifts far above the fair-use caps (say >60% of users pinned at cap), move to a hybrid: subscription + overage packs ($X for N extra deep validations). That is revenue from the happiest users without touching the entry price.

---

## 3. Free tier — what it should be

**Keep: 1/day, shallow depth, full public report.** The implementation is right:

- The full report (not a teaser) is the wedge — the report is the product's proof, and public report pages are the growth loop.
- 1/day (not 3) is what keeps the free tier's worst case at ~$0.65/user/mo instead of ~$2. Coded, atomic, race-tested.
- No credit card. No trial. The evidence quality *is* the trial.

**Recommended adjustments (product, not model):**
- Add **compare (free, on your own seeded or completed runs)** to the free tier's marketing copy — it's implemented server-side per-comparison with no LLM cost and near-zero fetch cost, and it's the best hook into Pro.
- Do **not** give free users re-validation. It re-spends a full fetch budget for a user who has already paid $0 — the current Pro-gating is correct.

---

## 4. Paid tiers

### Pro — $9/mo (keep at launch)
- 100 deep validations/mo (fair use), re-validation, comparison, history.
- Unit economics: 100 deep runs ≈ $4.20–5.00 marginal cost → **~45–53% gross margin** at $9. Healthy for a product with $0 fixed cost.
- The cap is generous in perception but bounded in reality; the "unlimited" trap is already avoided.
- **Anchor correctly:** the pricing page should translate the cap ("~3 new ideas researched every day") — 100 is an abstract number; 3/day is a workflow.

### Team — $29/mo (reposition as "Studio", watch the cap)
- 400 deep runs/mo ≈ $16.80–20.00 marginal cost → **~31–42% margin**. The thinnest tier.
- Fine as a launch price, but the margin is fragile if deep-run usage concentrates. Two options when data arrives: raise to $39, or hold price and treat it as the loss-leader for the future team workspace (Phase 6) where per-seat pricing fixes the economics properly.

### Not built yet, do not price yet
- **API access** (Team, "Phase 6" in earlier drafts): when built, this must be usage-priced per validation (not subscription), because API consumers are exactly the users who will push the caps. A $29 flat API is a money pit.
- **Report white-labeling / custom domains**: natural $19–29/mo add-on for agencies; zero marginal cost; strong later upsell.
- **Monitoring ("watch this idea")**: scheduled re-validation as a subscription tier of its own — it converts the pipeline from a research tool into an always-on signal product. Highest future-value tier; keep out of v1.

---

## 5. Suggested price ladder (summary)

| Tier | Price | What they get | Marginal cost ceiling | Margin |
|---|---|---|---|---|
| Free | $0 | 1 shallow/day, full public reports, compare on own runs | ~$0.65/mo | growth spend |
| Pro | **$9/mo** | 100 deep/mo, re-validation, comparison, history | ~$5.00 | ~45–53% |
| Studio (ex-Team) | **$29 → consider $39** at first pricing review | 400 deep/mo, priority queue | ~$20.00 | ~31–42% |
| Overage packs (later) | $5 per 25 extra deep runs | converts cap-pinned happy users | ~$1.00–1.25 | ~75–80% |

---

## 6. Market & international pricing

- **Nigeria / emerging markets (where the builder is based):** the current prices are calibrated to US/EU founder economics ($9 ≈ ₦13–14k). Two options, in order of preference:
  1. **Keep global pricing, launch with purchasing-power promotions** (e.g. 50% off first 3 months for select regions) rather than permanent regional tiers — simpler, no arbitrage headaches, Polar supports discount codes.
  2. Later, if traction concentrates in price-sensitive markets, add a regional price via Polar's supported currency/geo features.
- The **cost base is global** (FetchLayer + LLM are USD services), so regional pricing must still respect the ~$0.05 deep-run floor — never discount below ~3x marginal cost.
- **Do not launch with a lifetime deal.** LTDS export the product's worst risk (unbounded validation volume) to the future; the fair-use caps would clash with "lifetime" expectations publicly.

---

## 7. Unit-economics watchlist (what to measure from day one)

Already logged in the system, needs a dashboard:
1. **Validations per free user per week** — determines true free-tier CAC-in-kind.
2. **% of Pro users pinned at the 100/mo cap** — the signal to move to overage pricing.
3. **Cache hit rate** (target >20% within 30 days) — direct fetch-cost reduction as two users validating similar ideas share fetches.
4. **LLM tokens per validation** — logged per run today; alert if p95 drifts above 2x the launch median (model change, prompt regression).
5. **Blocked-response rate** (anti-metric) — a spike means FetchLayer quality trouble and wasted credits.
6. **Free→paid conversion** — at $0.65/free-user/mo cost, break-even on a Pro user requires just ~14 free users' worth of spend per conversion; the funnel is forgiving, the pricing has room.

---

## 8. Bottom line

Keep the implemented freemium shape — it is structurally sound and, unusually, was designed around the real cost model from day one. Tune the presentation (translate caps into workflows, surface compare as the free-tier hook, anchor Pro at "3 ideas/day"), hold $9 until pinning data justifies overage packs, watch the Team tier's thin margin, and never introduce anything (LTD, unlimited tiers, flat-priced API) that decouples revenue from the per-validation cost floor.
