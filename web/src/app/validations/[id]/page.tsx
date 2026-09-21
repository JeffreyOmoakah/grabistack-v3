"use client";

import Link from "next/link";
import { useParams, useRouter } from "next/navigation";
import { useEffect, useRef, useState } from "react";
import { ButtonLink, Container } from "@/components/ui";
import { AppHeader } from "@/components/AppHeader";
import { StepProgress } from "@/components/evidence";
import { getValidationStatus } from "@/lib/api";
import type { ValidationStatusResponse } from "@/lib/types";

const POLL_MS = 2000;

type Phase = "loading" | "processing" | "completed" | "failed";

export default function ValidationStatusPage() {
  const params = useParams<{ id: string }>();
  const router = useRouter();
  const id = params.id;

  const [phase, setPhase] = useState<Phase>("loading");
  const [status, setStatus] = useState<ValidationStatusResponse | null>(null);
  const timerRef = useRef<ReturnType<typeof setTimeout> | null>(null);

  useEffect(() => {
    let alive = true;

    async function poll() {
      try {
        const s = await getValidationStatus(id);
        if (!alive) return;
        setStatus(s);

        if (s.status === "completed") {
          setPhase("completed");
          // The full report is served by the public endpoint; navigate there
          // regardless of whether the status call inlined the result.
          router.replace(`/reports/${id}`);
          return;
        }
        if (s.status === "failed") {
          setPhase("failed");
          return;
        }
        setPhase("processing");
        timerRef.current = setTimeout(poll, POLL_MS);
      } catch {
        if (!alive) return;
        setPhase("failed");
      }
    }

    poll();
    return () => {
      alive = false;
      if (timerRef.current) clearTimeout(timerRef.current);
    };
  }, [id, router]);

  // Fallback: if navigation didn't happen (e.g. report endpoint briefly
  // unavailable), still leave the polling screen after a short delay.
  useEffect(() => {
    if (phase !== "completed") return;
    const t = setTimeout(() => router.replace(`/reports/${id}`), 600);
    return () => clearTimeout(t);
  }, [phase, id, router]);

  return (
    <>
      <AppHeader />
      <main className="min-h-screen bg-cream-wash">
      <Container className="flex max-w-[680px] flex-col gap-8 py-10 sm:py-16">
        <div>
          <p className="text-eyebrow font-medium uppercase">Validation</p>
          <h1 className="text-heading-sm mt-2 text-balance">
            {phase === "completed"
              ? "Report is ready"
              : phase === "failed"
                ? "Validation failed"
                : "Digging through Reddit…"}
          </h1>
          {status?.created_at && (
            <p className="text-caption mt-1 text-ash">
              Started{" "}
              {new Date(status.created_at).toLocaleTimeString(undefined, {
                hour: "2-digit",
                minute: "2-digit",
              })}{" "}
              · typically finishes in under a minute
            </p>
          )}
        </div>

        {phase === "failed" ? (
          <div className="rounded-xl border border-hairline bg-canvas-white p-8 text-center">
            <p className="text-body-sm text-ash">
              The pipeline hit an error
              {status?.error ? `: ${status.error}` : "."}
            </p>
            <div className="mt-5 flex justify-center gap-3">
              <ButtonLink href="/new" variant="primary">
                Try again
              </ButtonLink>
              <ButtonLink href="/dashboard" variant="neutral">
                Back to dashboard
              </ButtonLink>
            </div>
          </div>
        ) : (
          <div className="rounded-xl border border-hairline bg-canvas-white p-5">
            <StepProgress
              currentStep={status?.step ?? "expanding_queries"}
              error={undefined}
            />
            {phase === "completed" && (
              <p className="mt-4 text-center text-body-sm text-ash">
                Opening your report…
              </p>
            )}
          </div>
        )}

        <p className="text-caption text-center text-ash">
          The report will be public at{" "}
          <span className="text-ink">/reports/{id}</span> — share the link with
          anyone.
        </p>
      </Container>
    </main>
    </>
  );
}
