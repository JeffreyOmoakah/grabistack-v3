"use client";

import Link from "next/link";
import { useCallback, useEffect, useState } from "react";
import {
  ArrowLeftIcon,
  Button,
  ButtonLink,
  Container,
  DemandBadge,
  StatusBadge,
} from "@/components/ui";
import { AppHeader } from "@/components/AppHeader";
import { getDashboard } from "@/lib/api";
import type { ListResponse } from "@/lib/types";
import { FREE_DAILY_LIMIT } from "@/lib/types";

export default function DashboardPage() {
  const [page, setPage] = useState(1);
  const [data, setData] = useState<ListResponse | null>(null);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);

  const load = useCallback(() => {
    let alive = true;
    setLoading(true);
    setError(null);
    getDashboard(page)
      .then((res) => {
        if (alive) {
          setData(res);
          setLoading(false);
        }
      })
      .catch((err: unknown) => {
        if (alive) {
          setError(
            err instanceof Error
              ? err.message
              : "Something went wrong loading your validations."
          );
          setLoading(false);
        }
      });
    return () => {
      alive = false;
    };
  }, [page]);

  useEffect(() => load(), [load]);

  return (
    <>
      <AppHeader />
      <main className="min-h-screen bg-cream-wash">
        <Container className="flex flex-col gap-8 py-8 sm:py-12">
          <div className="flex flex-col gap-4 sm:flex-row sm:items-end sm:justify-between">
            <div>
              <h1 className="text-heading-sm">Your validations</h1>
              <p className="text-body-sm mt-2 text-ash">
                {data
                  ? `Free plan: ${FREE_DAILY_LIMIT} validation${FREE_DAILY_LIMIT === 1 ? "" : "s"} per day · ${data.total} total`
                  : "Loading…"}
              </p>
            </div>
            <ButtonLink href="/new" className="w-full shrink-0 sm:w-auto">
              New validation
            </ButtonLink>
          </div>

          <div className="overflow-hidden rounded-xl border border-hairline bg-canvas-white">
            {loading && !data ? (
              <div className="p-10 text-center text-body-sm text-ash">Loading…</div>
            ) : error ? (
              <ApiErrorState message={error} onRetry={load} />
            ) : !data || data.validations.length === 0 ? (
              <EmptyState />
            ) : (
              <ul className="divide-y divide-hairline">
                {data.validations.map((v) => (
                  <li
                    key={v.id}
                    className="flex flex-col gap-3 p-4 sm:flex-row sm:items-center sm:gap-4 sm:p-5"
                  >
                    <div className="min-w-0 flex-1">
                      <Link
                        href={`/validations/${v.id}`}
                        className="text-body-lg block truncate hover:underline"
                      >
                        {v.idea}
                      </Link>
                      <p className="text-caption mt-1 text-ash">
                        {new Date(v.created_at).toLocaleDateString(undefined, {
                          month: "short",
                          day: "numeric",
                          hour: "2-digit",
                          minute: "2-digit",
                        })}
                      </p>
                    </div>

                    {/* Badges + action share one row on phones so the card
                        stays compact instead of stacking three full-width
                        rows. They wrap to a second line only if genuinely
                        out of space. */}
                    <div className="flex flex-wrap items-center justify-between gap-2 sm:justify-end">
                      <div className="flex flex-wrap items-center gap-2">
                        <StatusBadge status={v.status} />
                        <DemandBadge signal={v.demand_signal} />
                      </div>
                      <ButtonLink
                        href={v.status === "completed" ? `/reports/${v.id}` : `/validations/${v.id}`}
                        variant={v.status === "completed" ? "primary" : "neutral"}
                        className="px-3 py-2 text-body-sm sm:ml-2"
                      >
                        {v.status === "completed" ? "Report" : "View"}
                      </ButtonLink>
                    </div>
                  </li>
                ))}
              </ul>
            )}

            {data && data.total_pages > 1 && (
              <div className="flex items-center justify-between gap-3 border-t border-hairline p-4">
                <button
                  className="min-h-[44px] rounded-lg px-2 text-body-sm text-ash transition-colors hover:bg-cream-wash hover:text-ink disabled:opacity-40"
                  disabled={page <= 1}
                  onClick={() => setPage((p) => p - 1)}
                >
                  ← Previous
                </button>
                <span className="text-caption whitespace-nowrap text-ash">
                  Page {data.page} of {data.total_pages}
                </span>
                <button
                  className="min-h-[44px] rounded-lg px-2 text-body-sm text-ash transition-colors hover:bg-cream-wash hover:text-ink disabled:opacity-40"
                  disabled={page >= data.total_pages}
                  onClick={() => setPage((p) => p + 1)}
                >
                  Next →
                </button>
              </div>
            )}
          </div>

          <p className="text-caption text-ash">
            Out of free validations?{" "}
            <Link href="/pricing" className="underline">
              Upgrade to Pro ($9/mo)
            </Link>{" "}
            for 100 validations a month, re-validation and comparisons.
          </p>
        </Container>
      </main>
    </>
  );
}

function ApiErrorState({ message, onRetry }: { message: string; onRetry: () => void }) {
  // "unreachable" is what lib/api.ts throws on network failure / timeout; 502
  // is what the /api/v1 proxy returns when it can't reach the Go API. Both
  // mean the backend wasn't reachable in time — give that case its own,
  // actionable copy instead of the generic "check the server" message.
  const backendDown = message.includes("unreachable") || message.includes("502");

  return (
    <div className="flex flex-col items-center gap-4 p-10 text-center sm:p-14">
      <span className="flex h-14 w-14 items-center justify-center rounded-xl bg-petal-pink text-2xl">
        ⚠️
      </span>
      <h2 className="text-subheading">Can&apos;t reach the API</h2>
      {backendDown ? (
        <>
          <p className="text-body-sm max-w-[440px] text-ash">
            The backend at <code className="text-ink">grabistack-v3.onrender.com</code>{" "}
            didn&apos;t respond in time. On Render&apos;s free tier it sleeps after
            ~15 minutes idle and can take up to a minute to wake up.
          </p>
          <ol className="text-body-sm max-w-[440px] list-decimal space-y-1.5 rounded-xl bg-cream-wash px-5 py-4 text-left text-ash">
            <li>Wait ~30 seconds while the service wakes up</li>
            <li>Hit retry — the first request warms it, the second usually lands</li>
            <li>
              Still stuck? Check the service status in the{" "}
              <a
                href="https://dashboard.render.com"
                target="_blank"
                rel="noopener noreferrer"
                className="underline"
              >
                Render dashboard
              </a>
            </li>
          </ol>
        </>
      ) : (
        <p className="text-body-sm max-w-[420px] text-ash">
          {message} — your validations can&apos;t load until the backend is reachable.
        </p>
      )}
      <div className="flex flex-col items-center gap-3 sm:flex-row">
        <Button variant="neutral" onClick={onRetry}>
          Retry
        </Button>
        <ButtonLink href="/" variant="ghost-light">
          <ArrowLeftIcon className="h-4 w-4" />
          Back to home
        </ButtonLink>
      </div>
    </div>
  );
}

function EmptyState() {
  return (
    <div className="flex flex-col items-center gap-4 p-10 text-center sm:p-14">
      <span className="flex h-14 w-14 items-center justify-center rounded-xl bg-mint-green text-2xl">
        🛰️
      </span>
      <h2 className="text-subheading">Nothing here yet</h2>
      <p className="text-body-sm max-w-[380px] text-ash">
        Drop in a SaaS idea and we&apos;ll pull what real people on Reddit are saying
        about the problem.
      </p>
      <ButtonLink href="/new">Run your first validation</ButtonLink>
    </div>
  );
}
