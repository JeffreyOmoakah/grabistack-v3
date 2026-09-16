"use client";

import { useEffect, useState } from "react";
import Link from "next/link";
import { useAuth } from "@clerk/nextjs";
import {
  ArrowLeftIcon,
  Button,
  ButtonLink,
  Container,
  DemandBadge,
  Pill,
} from "@/components/ui";
import { createComparison, getDashboard } from "@/lib/api";
import { isDemoMode } from "@/lib/demo-mode";
import { mockComparison, mockDashboard } from "@/lib/mock-data";
import type { ComparisonResponse, ValidationListItem } from "@/lib/types";

// The public compare experience is built on the seeded examples only —
// private dashboard data is never rendered to signed-out visitors.
const seededItems = mockDashboard.validations.filter(
  (v) => v.status === "completed"
) as ValidationListItem[];

function seededComparison(aId: string, bId: string): ComparisonResponse {
  // Deterministic per (a,b) so a refresh reproduces the same result.
  const forward = aId < bId;
  const [first, second] = forward ? [aId, bId] : [bId, aId];
  const base: ComparisonResponse = {
    ...mockComparison,
    id: `cmp_${first}_${second}`,
  };
  if (forward) return base;
  // Same comparison, sides swapped: flip every winner literal.
  const flip = (v: string) =>
    v === "validation_a"
      ? "validation_b"
      : v === "validation_b"
        ? "validation_a"
        : v;
  return {
    ...base,
    validation_a: base.validation_b,
    validation_b: base.validation_a,
    diff: {
      ...base.diff,
      stronger_demand: flip(base.diff.stronger_demand),
      more_spending: flip(base.diff.more_spending),
      more_pain: flip(base.diff.more_pain),
      overall_winner: flip(base.diff.overall_winner),
    },
  };
}

export default function ComparePage() {
  const { isSignedIn, isLoaded } = useAuth();
  const live = isDemoMode() || isSignedIn === true;

  const [items, setItems] = useState<ValidationListItem[]>([]);
  const [aId, setAId] = useState("");
  const [bId, setBId] = useState("");
  const [result, setResult] = useState<ComparisonResponse | null>(null);
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState<string | null>(null);

  // Signed-out visitors get the seeded comparison immediately — no fetch,
  // no loading state, refresh-persistent by construction.
  useEffect(() => {
    if (isLoaded && !live) {
      setItems(seededItems);
      if (seededItems.length >= 2) {
        setAId(seededItems[0].id);
        setBId(seededItems[1].id);
        setResult(seededComparison(seededItems[0].id, seededItems[1].id));
      }
      return;
    }
    if (isLoaded && live) {
      getDashboard(1)
        .then((res) => {
          const completed = res.validations.filter((v) => v.status === "completed");
          setItems(completed);
          if (completed.length >= 2) {
            setAId(completed[0].id);
            setBId(completed[1].id);
          }
        })
        .catch(() => {
          // API unreachable: items stay empty and the page shows its
          // "Need two completed validations" state — no mock data in live mode.
        });
    }
  }, [isLoaded, live]);

  async function handleCompare() {
    if (!aId || !bId || aId === bId) {
      setError("Pick two different completed validations.");
      return;
    }
    // Signed-out: recompute the seeded diff client-side (deterministic).
    if (!live) {
      setResult(seededComparison(aId, bId));
      return;
    }
    setLoading(true);
    setError(null);
    try {
      const res = await createComparison({ validation_a_id: aId, validation_b_id: bId });
      setResult(res);
    } catch {
      setError("Comparison failed. Try again.");
    } finally {
      setLoading(false);
    }
  }

  const completed = items;

  return (
    <main className="min-h-screen bg-cream-wash">
      <Container className="flex flex-col gap-8 px-5 py-10 sm:gap-10 sm:px-8 sm:py-16">
        <div>
          <Link
            href="/"
            className="inline-flex items-center gap-2 rounded-lg py-2 pr-3 text-body-sm text-ash transition-colors hover:text-ink focus-visible:shadow-subtle sm:-ml-3 sm:py-0"
          >
            <ArrowLeftIcon className="h-4 w-4 shrink-0" />
            Back to home
          </Link>
        </div>

        <div>
          <p className="text-eyebrow font-medium uppercase">Compare</p>
          <h1 className="text-heading-sm mt-2 text-balance">
            Two ideas. One honest verdict.
          </h1>
          <p className="text-body-sm mt-2 max-w-[560px] text-ash">
            Put two validated ideas head to head — demand, spending signals, and pain
            volume side by side.
          </p>
          {!live && (
            <Pill className="mt-3 bg-canary-yellow text-ink">Example comparison</Pill>
          )}
        </div>

        {!isLoaded ? (
          <div className="p-10 text-center text-body-sm text-ash">Loading…</div>
        ) : completed.length < 2 ? (
          <div className="rounded-xl border border-hairline bg-canvas-white p-8 text-center sm:p-10">
            <h2 className="text-subheading">Need two completed validations</h2>
            <p className="text-body-sm mx-auto mt-2 max-w-[420px] text-ash">
              Run at least two validations first, then come back to compare them.
            </p>
            <div className="mt-5 flex flex-col items-center justify-center gap-3 sm:flex-row">
              <ButtonLink href="/new" className="w-full sm:w-auto">
                Run a validation
              </ButtonLink>
              <ButtonLink href="/" variant="ghost-light" className="w-full sm:w-auto">
                Back to home
              </ButtonLink>
            </div>
          </div>
        ) : (
          <>
            <div className="flex flex-col items-stretch gap-3 sm:flex-row sm:items-end">
              <Selector
                label="Idea A"
                value={aId}
                onChange={setAId}
                items={completed}
                other={bId}
              />
              <span className="hidden self-center pb-3 text-body-lg text-ash sm:block">
                vs
              </span>
              <Selector
                label="Idea B"
                value={bId}
                onChange={setBId}
                items={completed}
                other={aId}
              />
              <Button
                onClick={handleCompare}
                disabled={loading || !aId || !bId || aId === bId}
                className="h-12 w-full shrink-0 sm:mb-0 sm:w-auto"
              >
                {loading ? "Comparing…" : "Compare"}
              </Button>
            </div>

            {error && (
              <p className="rounded-lg bg-petal-pink px-4 py-3 text-body-sm text-ink">
                {error}
              </p>
            )}

            {result && <ComparisonResult result={result} signedIn={live} />}
          </>
        )}
      </Container>
    </main>
  );
}

function Selector({
  label,
  value,
  onChange,
  items,
  other,
}: {
  label: string;
  value: string;
  onChange: (v: string) => void;
  items: ValidationListItem[];
  other: string;
}) {
  return (
    <label className="flex-1">
      <span className="text-caption uppercase text-ash">{label}</span>
      <select
        value={value}
        onChange={(e) => onChange(e.target.value)}
        className="mt-1.5 h-12 w-full appearance-none rounded-xl border border-hairline bg-canvas-white px-4 text-body text-ink outline-none focus:shadow-subtle"
      >
        {items
          .filter((i) => i.id !== other || i.id === value)
          .map((i) => (
            <option key={i.id} value={i.id}>
              {i.idea}
            </option>
          ))}
      </select>
    </label>
  );
}

function ComparisonResult({
  result,
  signedIn,
}: {
  result: ComparisonResponse;
  signedIn: boolean;
}) {
  const { validation_a: a, validation_b: b, diff } = result;
  const winnerIsA =
    diff.overall_winner === "validation_a" || diff.overall_winner === a.id;
  const tie = diff.overall_winner === "tie";

  return (
    <div className="flex flex-col gap-6">
      <div className="grid gap-4 md:grid-cols-2">
        <SummaryCard summary={a} winner={winnerIsA} tie={tie} />
        <SummaryCard summary={b} winner={!winnerIsA} tie={tie} />
      </div>

      <div className="rounded-xl bg-midnight-indigo p-5 sm:p-8">
        <Pill className="bg-canvas-white/15 text-canvas-white">Verdict</Pill>
        <h2 className="text-subheading mt-3 text-canvas-white">
          {tie
            ? "Too close to call"
            : `${winnerIsA ? "Idea A" : "Idea B"} shows the stronger signal`}
        </h2>
        <p className="text-body-sm mt-3 max-w-[640px] leading-relaxed text-canvas-white/70">
          {diff.summary}
        </p>
        <div className="mt-6 grid grid-cols-1 gap-3 sm:grid-cols-3">
          <DiffStat
            label="Stronger demand"
            value={diff.stronger_demand.replace("validation_", "Idea ")}
          />
          <DiffStat
            label="More spending"
            value={diff.more_spending.replace("validation_", "Idea ")}
          />
          <DiffStat label="More pain" value={diff.more_pain.replace("validation_", "Idea ")} />
        </div>
        {!signedIn && (
          <div className="mt-6 flex flex-col gap-3 sm:flex-row">
            <ButtonLink href="/reports/val_demo1" variant="white" className="w-full sm:w-auto">
              Read the full example report
            </ButtonLink>
            <ButtonLink
              href="/sign-up"
              variant="ghost-light"
              className="w-full sm:w-auto"
            >
              Compare your own ideas — free
            </ButtonLink>
          </div>
        )}
      </div>
    </div>
  );
}

function SummaryCard({
  summary,
  winner,
  tie,
}: {
  summary: ComparisonResponse["validation_a"];
  winner: boolean;
  tie: boolean;
}) {
  return (
    <div
      className={`rounded-xl bg-canvas-white p-5 sm:p-6 ${
        winner && !tie
          ? "shadow-raised ring-1 ring-ink/10"
          : "border border-hairline"
      }`}
    >
      <div className="flex items-start justify-between gap-3">
        <h3 className="text-body-lg text-balance">{summary.idea}</h3>
        {winner && !tie && <Pill className="bg-mint-green text-ink">Leading</Pill>}
        {tie && <Pill className="bg-cream-wash text-ash">Tied</Pill>}
      </div>
      <div className="mt-3">
        <DemandBadge signal={summary.demand_signal} />
      </div>
      <dl className="mt-5 grid grid-cols-3 gap-2 text-center sm:gap-3">
        <Stat label="Scored" value={summary.total_scored} />
        <Stat label="Spending" value={summary.spending_count} tile="bg-canary-yellow" />
        <Stat label="Pain" value={summary.pain_count} tile="bg-mint-green" />
      </dl>
      <p className="mt-4 text-caption text-ash">Verdict: {summary.verdict}</p>
      <div className="mt-4">
        <ButtonLink href={`/reports/${summary.id}`} variant="neutral" className="w-full">
          Open report
        </ButtonLink>
      </div>
    </div>
  );
}

function Stat({ label, value, tile = "bg-cream-wash" }: { label: string; value: number; tile?: string }) {
  return (
    <div className={`rounded-lg ${tile} px-2 py-3`}>
      <dt className="text-caption text-ink/60">{label}</dt>
      <dd className="text-subheading">{value}</dd>
    </div>
  );
}

function DiffStat({ label, value }: { label: string; value: string }) {
  return (
    <div className="rounded-xl bg-canvas-white/10 p-4">
      <p className="text-caption text-canvas-white/50">{label}</p>
      <p className="text-body mt-1 text-canvas-white">{value}</p>
    </div>
  );
}
