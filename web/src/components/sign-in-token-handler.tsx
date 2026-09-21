"use client";

import { useEffect, useRef, useState } from "react";
import { useRouter } from "next/navigation";
import { useSignIn, useUser } from "@clerk/nextjs";
import { isDemoMode } from "@/lib/demo-mode";

/**
 * Consumes a Clerk sign-in token (from /sign-in?token=<jwt>) using the
 * ticket strategy, then forwards to the dashboard. Mirrors Clerk's
 * documented email-link flow. Rendered only in live mode with a token
 * present; renders the plain sign-in form otherwise.
 */
export function SignInTokenHandler({ token }: { token: string }) {
  const router = useRouter();
  const { signIn } = useSignIn();
  const { isSignedIn } = useUser();
  const [error, setError] = useState<string | null>(null);
  const attempted = useRef(false);

  useEffect(() => {
    if (isDemoMode() || !signIn || isSignedIn || attempted.current) return;
    attempted.current = true;

    (async () => {
      try {
        const status = await signIn.create({ strategy: "ticket", ticket: token });
        if (status.status === "complete") {
          router.push("/dashboard");
          router.refresh();
          return;
        }
        // Incomplete means a task is pending (e.g. MFA) — fall back to the form.
        setError("This sign-in link needs an extra step. Sign in with your password.");
      } catch {
        setError("This sign-in link is invalid or has expired. Sign in normally.");
      }
    })();
  }, [signIn, token, isSignedIn, router]);

  if (error) {
    return (
      <div className="w-full rounded-xl bg-canvas-white p-8 text-center shadow-subtle">
        <p className="text-body-sm text-ash">{error}</p>
      </div>
    );
  }

  return (
    <div className="w-full rounded-xl bg-canvas-white p-8 text-center shadow-subtle">
      <p className="text-body-sm font-medium text-ink">Signing you in…</p>
      <p className="text-caption mt-2 text-ash">One moment while we verify your link.</p>
    </div>
  );
}
