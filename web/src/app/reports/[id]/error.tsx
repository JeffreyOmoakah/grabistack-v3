"use client";

import { Button, ButtonLink, Container } from "@/components/ui";

// Error boundary scoped to /reports/[id]: any SSR failure (bad payload,
// API blip) shows this branded page instead of the framework's raw
// "A server error occurred" screen.
export default function ReportError({ reset }: { reset: () => void }) {
  return (
    <main className="flex min-h-screen items-center justify-center bg-cream-wash">
      <Container className="flex max-w-md flex-col items-center gap-4 text-center">
        <span className="text-display text-ink/10">500</span>
        <h1 className="text-heading-sm">Report could not load</h1>
        <p className="text-body-sm text-ash">
          Something went wrong while loading this report. It&apos;s usually
          temporary — try again, or head back home.
        </p>
        <div className="flex gap-3">
          <Button variant="primary" onClick={reset}>
            Reload
          </Button>
          <ButtonLink href="/" variant="neutral">
            Back to home
          </ButtonLink>
        </div>
      </Container>
    </main>
  );
}
