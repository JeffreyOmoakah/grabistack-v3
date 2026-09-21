import type { Metadata } from "next";
import { SignUp } from "@clerk/nextjs";
import { Container } from "@/components/ui";
import { Logo } from "@/components/logo";
import { isDemoMode } from "@/lib/demo-mode";

export const metadata: Metadata = { title: "Create account" };

export default async function SignUpPage({
  searchParams,
}: {
  searchParams: Promise<{ email?: string }>;
}) {
  const { email } = await searchParams;

  return (
    <main className="flex min-h-screen flex-col items-center justify-center gap-8 bg-cream-wash p-6">
      <Logo />
      <Container className="flex max-w-md flex-col items-center">
        {isDemoMode() ? (
          <div className="w-full rounded-xl bg-canvas-white p-8 text-center shadow-subtle">
            <p className="text-body-sm font-medium text-ink">Demo mode</p>
            <p className="text-caption mt-2 text-ash">
              Clerk keys aren&apos;t configured, so authentication is disabled. Set
              NEXT_PUBLIC_CLERK_PUBLISHABLE_KEY to enable real sign-up.
            </p>
            <a
              href="/new"
              className="mt-5 inline-flex h-12 items-center justify-center rounded-lg bg-ink px-4 text-body text-canvas-white transition-colors hover:bg-charcoal"
            >
              Run a validation
            </a>
          </div>
        ) : (
          <SignUp
            /* Email arrives from the landing-page hero form (?email=…):
               prefill the sign-up field so the user doesn't retype it. */
            initialValues={email ? { emailAddress: email } : undefined}
          />
        )}
      </Container>
    </main>
  );
}
