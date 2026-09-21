"use client";

import Link from "next/link";
import { usePathname } from "next/navigation";
import { useEffect, useRef, useState } from "react";
import { SignedIn, SignedOut, UserButton } from "@clerk/nextjs";
import { isDemoMode } from "@/lib/demo-mode";
import { ButtonLink } from "./ui";
import { Logo } from "./logo";

function HamburgerIcon({ open }: { open: boolean }) {
  return (
    <svg width="22" height="22" viewBox="0 0 22 22" fill="none" stroke="currentColor" strokeWidth="1.8" strokeLinecap="round" aria-hidden>
      {open ? (
        <path d="M5 5l12 12M17 5L5 17" />
      ) : (
        <path d="M3.5 6.5h15M3.5 11h15M3.5 15.5h15" />
      )}
    </svg>
  );
}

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
        {/* Full label overflows the bar below sm — the menu carries it instead */}
        <ButtonLink href="/new" className="hidden sm:inline-flex">New validation</ButtonLink>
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
          <MobileMenu />
        </div>
      </div>
    </header>
  );
}

// Mobile navigation: the inline nav links are hidden below md, so they
// need their own surface. Renders as a real, visible button (bordered pill,
// ≥44px touch target, pressed state) plus a dropdown panel.
function MobileMenu() {
  const [open, setOpen] = useState(false);
  const containerRef = useRef<HTMLDivElement>(null);
  const buttonRef = useRef<HTMLButtonElement>(null);

  // Close on Escape or when a pointer goes down outside the whole widget.
  // pointerdown (not click) is the reliable signal on iOS Safari and older
  // Android WebViews, where tap-derived clicks can arrive late or be
  // swallowed. The toggle button is excluded via contains() so the opening
  // tap can't instantly close the menu; it toggles itself via onClick.
  useEffect(() => {
    if (!open) return;
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.key === "Escape") setOpen(false);
    };
    const onPointerDownOutside = (e: PointerEvent) => {
      const target = e.target as Node | null;
      if (
        containerRef.current &&
        target &&
        !containerRef.current.contains(target) &&
        !buttonRef.current?.contains(target)
      ) {
        setOpen(false);
      }
    };
    document.addEventListener("keydown", onKeyDown);
    document.addEventListener("pointerdown", onPointerDownOutside, true);
    return () => {
      document.removeEventListener("keydown", onKeyDown);
      document.removeEventListener("pointerdown", onPointerDownOutside, true);
    };
  }, [open]);

  return (
    <div ref={containerRef} className="relative md:hidden">
      <button
        ref={buttonRef}
        type="button"
        aria-label={open ? "Close menu" : "Open menu"}
        aria-expanded={open}
        aria-haspopup="menu"
        aria-controls="mobile-menu"
        onClick={() => setOpen((v) => !v)}
        className={`inline-flex h-11 w-11 cursor-pointer items-center justify-center rounded-full border transition-colors duration-150 active:scale-95 ${
          open
            ? "border-ink/20 bg-ink text-canvas-white"
            : "border-hairline bg-canvas-white text-ink shadow-subtle hover:bg-cream-wash"
        }`}
      >
        <HamburgerIcon open={open} />
      </button>
      {open && (
        <nav
          id="mobile-menu"
          className="absolute right-0 top-[54px] z-50 w-64 max-w-[calc(100vw-40px)] rounded-xl border border-hairline bg-canvas-white p-2 shadow-raised"
        >
          <div className="flex flex-col gap-1">
            <Link
              href="/#how-it-works"
              onClick={() => setOpen(false)}
              className="rounded-lg px-3 py-3 text-body text-ink/80 hover:bg-cream-wash"
            >
              How it works
            </Link>
            <Link
              href="/pricing"
              onClick={() => setOpen(false)}
              className="rounded-lg px-3 py-3 text-body text-ink/80 hover:bg-cream-wash"
            >
              Pricing
            </Link>
            <Link
              href="/compare"
              onClick={() => setOpen(false)}
              className="rounded-lg px-3 py-3 text-body text-ink/80 hover:bg-cream-wash"
            >
              Compare
            </Link>
            <SignedOut>
              <Link
                href="/sign-in"
                onClick={() => setOpen(false)}
                className="rounded-lg px-3 py-3 text-body text-ink/80 hover:bg-cream-wash"
              >
                Sign in
              </Link>
            </SignedOut>
            <SignedIn>
              {/* These pages are reachable only via the bar's inline CTAs on
                  desktop, which are hidden below sm — mirror them here. */}
              <Link
                href="/dashboard"
                onClick={() => setOpen(false)}
                className="rounded-lg px-3 py-3 text-body text-ink/80 hover:bg-cream-wash"
              >
                Dashboard
              </Link>
              <Link
                href="/new"
                onClick={() => setOpen(false)}
                className="rounded-lg px-3 py-3 text-body text-ink/80 hover:bg-cream-wash"
              >
                New validation
              </Link>
            </SignedIn>
          </div>
        </nav>
      )}
    </div>
  );
}
