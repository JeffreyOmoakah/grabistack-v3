"use client";

import { useRouter } from "next/navigation";
import { useState } from "react";
import { Button, Input } from "./ui";

/**
 * Hero email capture. Submitting carries the typed email to /sign-up, where
 * Clerk's sign-up form is prefilled with it — a real step into the product,
 * not a fake "you're on the list" label.
 */
export function EmailCapture() {
  const router = useRouter();
  const [email, setEmail] = useState("");
  const [submitting, setSubmitting] = useState(false);

  return (
    <form
      className="flex w-full max-w-[480px] flex-col gap-3 sm:flex-row"
      onSubmit={(e) => {
        e.preventDefault();
        if (!email.trim() || submitting) return;
        setSubmitting(true);
        router.push(`/sign-up?email=${encodeURIComponent(email.trim())}`);
      }}
    >
      <Input
        type="email"
        required
        placeholder="you@startup.com"
        value={email}
        onChange={(e) => setEmail(e.target.value)}
        aria-label="Work email"
      />
      <Button type="submit" disabled={submitting} className="shrink-0">
        {submitting ? "Taking you there…" : "Sign up"}
      </Button>
    </form>
  );
}
