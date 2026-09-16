"use client";

import Link from "next/link";
import { useCallback, useEffect, useState } from "react";
import {
  Button,
  ButtonLink,
  Container,
  DemandBadge,
  StatusBadge,
} from "@/components/ui";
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
    <main className="min-h-screen bg-cream-wash">
      <Container className="flex flex-col gap-8 py-12">
        <div className="flex flex-wrap items-end justify-between gap-4">
          <div>
            <h1 className="text-heading-sm">Your validations</h1>
            <p className="text-body-sm mt-2 text-ash">
              {data
                ? `Free plan: ${FREE_DAILY_LIMIT} validation${FREE_DAILY_LIMIT === 1 ? "" : "s"} per day · ${data.total} total`
                : "Loading…"}
            </p>
          </div>
          <ButtonLink href="/new">New validation</ButtonLink>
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
                  className="flex flex-col gap-3 p-5 sm:flex-row sm:items-center"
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

                  <div className="flex flex-wrap items-center gap-2">
                    <StatusBadge status={v.status} />
                    <DemandBadge signal={v.demand_signal} />
                  </div>

                  <div className="flex items-center gap-2 sm:ml-4">
                    <ButtonLink
                      href={v.status === "completed" ? `/reports/${v.id}` : `/validations/${v.id}`}
                      variant={v.status === "completed" ? "primary" : "neutral"}
                      className="px-3 py-2 text-body-sm"
                    >
                      {v.status === "completed" ? "Report" : "View"}
                    </ButtonLink>
                  </div>
                </li>
              ))}
            </ul>
          )}

          {data && data.total_pages > 1 && (
            <div className="flex items-center justify-between border-t border-hairline p-4">
              <button
                className="text-body-sm text-ash hover:text-ink disabled:opacity-40"
                disabled={page <= 1}
                onClick={() => setPage((p) => p - 1)}
              >
                ← Previous
              </button>
              <span className="text-caption text-ash">
                Page {data.page} of {data.total_pages}
              </span>
              <button
                className="text-body-sm text-ash hover:text-ink disabled:opacity-40"
                disabled={page >= data.total_pages}
                onClick={() => setPage((p) => p + 1)}
              >
                Next →
              </button>
            </div>
          )}
        </div>

        <p className="text-caption text-ash">
          Out of free validations? <Link href="/pricing" className="underline">Upgrade to Pro ($9/mo)</Link> for
          100 validations a month, re-validation and comparisons.
        </p>
      </Container>
    </main>
  );
}

function ApiErrorState({ message, onRetry }: { message: string; onRetry: () => void }) {
  return (
    <div className="flex flex-col items-center gap-4 p-14 text-center">
      <span className="flex h-14 w-14 items-center justify-center rounded-xl bg-petal-pink text-2xl">
        ⚠️
      </span>
      <h2 className="text-subheading">Can&apos;t reach the API</h2>
      <p className="text-body-sm max-w-[420px] text-ash">
        {message} — your validations can&apos;t load until the backend is
        reachable. Check that the Go server is running, then retry.
      </p>
      <Button variant="neutral" onClick={onRetry}>
        Retry
      </Button>
    </div>
  );
}

function EmptyState() {
  return (
    <div className="flex flex-col items-center gap-4 p-14 text-center">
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
