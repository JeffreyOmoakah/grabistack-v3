import type { Metadata } from "next";
import { SignIn } from "@clerk/nextjs";
import { Container } from "@/components/ui";
import { Logo } from "@/components/logo";
import { isDemoMode } from "@/lib/demo-mode";

export const metadata: Metadata = { title: "Sign in" };

export default function SignInPage() {
  return (
    <main className="flex min-h-screen flex-col items-center justify-center gap-8 bg-cream-wash p-6">
      <Logo />
      <Container className="flex max-w-md flex-col items-center">
        {isDemoMode() ? (
          <div className="w-full rounded-xl bg-canvas-white p-8 text-center shadow-subtle">
            <p className="text-body-sm font-medium text-ink">Demo mode</p>
            <p className="text-caption mt-2 text-ash">
              Clerk keys aren&apos;t configured, so authentication is disabled. Every
              page renders with sample data — set
              NEXT_PUBLIC_CLERK_PUBLISHABLE_KEY to enable real sign-in.
            </p>
            <a
              href="/dashboard"
              className="mt-5 inline-flex h-12 items-center justify-center rounded-lg bg-ink px-4 text-body text-canvas-white transition-colors hover:bg-charcoal"
            >
              Continue to dashboard
            </a>
          </div>
        ) : (
          <SignIn />
        )}
      </Container>
    </main>
  );
}
