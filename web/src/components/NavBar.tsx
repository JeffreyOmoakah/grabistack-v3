"use client";

import Link from "next/link";
import { usePathname } from "next/navigation";
import { SignedIn, SignedOut, UserButton } from "@clerk/nextjs";
import { isDemoMode } from "@/lib/demo-mode";
import { ButtonLink } from "./ui";
import { Logo } from "./logo";

function AuthControls() {
  if (isDemoMode()) {
    // Demo mode: render sign-in/up links without Clerk hooks
    return (
      <>
        <ButtonLink href="/sign-in" variant="ghost-light" className="hidden sm:inline-flex">
          Sign in
        </ButtonLink>
        <ButtonLink href="/new">Start free</ButtonLink>
      </>
    );
  }
  return (
    <>
      <SignedOut>
        <ButtonLink href="/sign-in" variant="ghost-light" className="hidden sm:inline-flex">
          Sign in
        </ButtonLink>
        <ButtonLink href="/sign-up">Start free</ButtonLink>
      </SignedOut>
      <SignedIn>
        <ButtonLink href="/dashboard" variant="ghost-light" className="hidden sm:inline-flex">
          Dashboard
        </ButtonLink>
        <ButtonLink href="/new">New validation</ButtonLink>
        <UserButton />
      </SignedIn>
    </>
  );
}

export function NavBar() {
  const pathname = usePathname();

  if (pathname?.startsWith("/reports/")) {
    // Public reports get a minimal chrome-free header
    return (
      <header className="sticky top-0 z-40 border-b border-hairline bg-canvas-white/80 nav-blur">
        <div className="mx-auto flex h-[62px] w-full max-w-[1200px] items-center justify-between px-5 sm:px-8">
          <Link href="/" aria-label="Grabistack home">
            <Logo />
          </Link>
          <ButtonLink href="/" variant="neutral">
            Try your idea
          </ButtonLink>
        </div>
      </header>
    );
  }

  return (
    <header className="sticky top-0 z-40 border-b border-hairline bg-canvas-white/80 nav-blur">
      <div className="mx-auto flex h-[62px] w-full max-w-[1200px] items-center justify-between px-5 sm:px-8">
        <div className="flex items-center gap-8">
          <Link href="/" aria-label="Grabistack home">
            <Logo />
          </Link>
          <nav className="hidden items-center gap-6 md:flex">
            <Link
              href="/#how-it-works"
              className="text-body-sm text-ink/70 hover:text-ink"
            >
              How it works
            </Link>
            <Link href="/pricing" className="text-body-sm text-ink/70 hover:text-ink">
              Pricing
            </Link>
            <Link href="/compare" className="text-body-sm text-ink/70 hover:text-ink">
              Compare
            </Link>
          </nav>
        </div>

        <div className="flex items-center gap-2">
          <AuthControls />
        </div>
      </div>
    </header>
  );
}
