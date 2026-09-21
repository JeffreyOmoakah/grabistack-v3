"use client";

import { useRouter } from "next/navigation";
import { useState } from "react";
import { Button, Container, Textarea, Input } from "@/components/ui";
import { AppHeader } from "@/components/AppHeader";
import { createValidation, ApiError } from "@/lib/api";

const EXAMPLES = [
  "AI study planner for university students",
  "Standup bot that reads Linear tickets",
  "Carbon tracking API for freight companies",
];

export default function NewValidationPage() {
  const router = useRouter();
  const [idea, setIdea] = useState("");
  const [context, setContext] = useState("");
  const [submitting, setSubmitting] = useState(false);
  const [error, setError] = useState<string | null>(null);

  async function handleSubmit(e: React.FormEvent) {
    e.preventDefault();
    if (!idea.trim() || submitting) return;
    setSubmitting(true);
    setError(null);
    try {
      const res = await createValidation(idea.trim(), context.trim());
      router.push(`/validations/${res.id}`);
    } catch (err) {
      setError(
        err instanceof ApiError
          ? err.message
          : "Something went wrong starting the validation. Try again."
      );
      setSubmitting(false);
    }
  }

  return (
    <>
      <AppHeader />
      <main className="min-h-screen bg-cream-wash">
      <Container className="flex max-w-[720px] flex-col gap-8 py-10 sm:py-16">
        <div>
          <p className="text-eyebrow font-medium uppercase">New validation</p>
          <h1 className="text-heading-sm mt-2 text-balance">
            What&apos;s the idea? One sentence is enough.
          </h1>
          <p className="text-body-sm mt-2 text-ash">
            We&apos;ll expand it into searches across Reddit, score every mention, and
            hand you the evidence. Takes about a minute.
          </p>
        </div>

        <form onSubmit={handleSubmit} className="flex flex-col gap-4">
          <div className="rounded-xl border border-hairline bg-canvas-white p-5 shadow-soft">
            <label htmlFor="idea" className="text-body-sm font-medium text-ink">
              Your SaaS idea
            </label>
            <Input
              id="idea"
              className="mt-2"
              placeholder="e.g. AI study planner for university students"
              value={idea}
              onChange={(e) => setIdea(e.target.value)}
              maxLength={280}
              required
              autoFocus
            />

            <label
              htmlFor="context"
              className="text-body-sm mt-5 block font-medium text-ink"
            >
              Context <span className="font-normal text-ash">(optional)</span>
            </label>
            <Textarea
              id="context"
              className="mt-2 min-h-[96px] resize-y"
              placeholder="Who is it for? What does it replace? Any constraints?"
              value={context}
              onChange={(e) => setContext(e.target.value)}
              maxLength={2000}
            />

            {error && (
              <p className="mt-4 rounded-lg bg-petal-pink px-4 py-3 text-body-sm text-ink">
                {error}
              </p>
            )}

            <div className="mt-5 flex flex-col-reverse items-stretch justify-between gap-4 sm:flex-row sm:items-center">
              <p className="text-caption text-ash">
                Free plan: 1 validation per day
              </p>
              <Button
                type="submit"
                disabled={submitting || !idea.trim()}
                className="shrink-0 sm:w-auto"
              >
                {submitting ? "Starting…" : "Validate idea"}
              </Button>
            </div>
          </div>
        </form>

        <div>
          <p className="text-caption uppercase text-ash">Need inspiration?</p>
          <div className="mt-3 flex flex-wrap gap-2">
            {EXAMPLES.map((ex) => (
              <button
                key={ex}
                onClick={() => setIdea(ex)}
                className="cursor-pointer rounded-full bg-canvas-white px-4 py-2 text-body-sm text-ink/70 shadow-subtle transition-colors hover:text-ink"
              >
                {ex}
              </button>
            ))}
          </div>
        </div>
      </Container>
    </main>
    </>
  );
}
