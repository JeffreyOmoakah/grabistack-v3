"use client";

import Link from "next/link";
import { SignedIn, SignedOut, UserButton } from "@clerk/nextjs";
import { isDemoMode } from "@/lib/demo-mode";
import { ButtonLink } from "./ui";
import { LogoMark } from "./logo";

function HomeIcon() {
  return (
    <svg
      width="15"
      height="15"
      viewBox="0 0 16 16"
      fill="none"
      stroke="currentColor"
      strokeWidth="1.5"
      strokeLinecap="round"
      strokeLinejoin="round"
      aria-hidden
    >
      <path d="M2.5 6.5 8 2l5.5 4.5V13a1 1 0 0 1-1 1h-9a1 1 0 0 1-1-1V6.5z" />
      <path d="M6 14v-4.5h4V14" />
    </svg>
  );
}

/**
 * App-shell header for signed-in product pages (dashboard, new validation,
 * validation status). The marketing NavBar doesn't render here, so this bar
 * carries the brand: the logo links back to the landing page, next to an
 * explicit "Home" button for discoverability. Mirrors the marketing bar's
 * 62px height, hairline border, and blur so the product feels continuous.
 *
 * On phones the "Home" label collapses to the icon-only button (the logo is
 * still the home link) so everything fits a 375px viewport.
 */
export function AppHeader() {
  const demo = isDemoMode();

  return (
    <header className="sticky top-0 z-40 border-b border-hairline bg-canvas-white/80 nav-blur">
      <div className="mx-auto flex h-[62px] w-full max-w-[1200px] items-center justify-between gap-2 px-5 sm:px-8">
        <div className="flex min-w-0 items-center gap-2 sm:gap-3">
          <Link
            href="/"
            aria-label="Grabistack home"
            className="flex shrink-0 items-center gap-2 rounded-xl px-1.5 py-1.5 transition-colors hover:bg-cream-wash"
          >
            <LogoMark size={26} />
            <span className="text-body-sm font-medium tracking-tight">Grabistack</span>
          </Link>
          <Link
            href="/"
            aria-label="Back to landing page"
            className="inline-flex h-9 items-center gap-1.5 rounded-lg bg-pearl px-3 text-body-sm text-ink transition-colors hover:bg-stone/40"
          >
            <HomeIcon />
            <span className="hidden sm:inline">Home</span>
          </Link>
        </div>

        <div className="flex shrink-0 items-center gap-2">
          <ButtonLink href="/new" className="hidden px-3 py-2 text-body-sm md:inline-flex">
            New validation
          </ButtonLink>
          {demo ? (
            <ButtonLink href="/sign-in" variant="ghost-light" className="px-3 py-2 text-body-sm">
              Sign in
            </ButtonLink>
          ) : (
            <>
              <SignedOut>
                <ButtonLink href="/sign-in" variant="ghost-light" className="px-3 py-2 text-body-sm">
                  Sign in
                </ButtonLink>
              </SignedOut>
              <SignedIn>
                <UserButton />
              </SignedIn>
            </>
          )}
        </div>
      </div>
    </header>
  );
}
