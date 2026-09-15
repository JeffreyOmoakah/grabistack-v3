import Link from "next/link";
import { ButtonLink, Container } from "./ui";
import { Logo } from "./logo";

export function Footer() {
  return (
    <footer className="bg-charcoal text-canvas-white">
      <Container className="flex flex-col items-center gap-10 py-20 text-center">
        <h2 className="text-heading text-balance">
          Stop guessing.
          <br />
          Read the evidence.
        </h2>
        <p className="text-body-lg max-w-[560px] text-canvas-white/60">
          Your next SaaS idea is already being discussed on Reddit. Find out what
          people are actually saying — before you write a line of code.
        </p>
        <div className="flex flex-wrap items-center justify-center gap-3">
          <ButtonLink href="/new" variant="white">
            Validate your idea
          </ButtonLink>
          <ButtonLink href="/pricing" variant="ghost-dark">
            See pricing
          </ButtonLink>
        </div>

        <div className="mt-8 flex w-full flex-col items-center justify-between gap-6 border-t border-canvas-white/10 pt-8 sm:flex-row">
          <Logo dark />
          <nav className="flex flex-wrap items-center justify-center gap-6 text-body-sm text-canvas-white/60">
            <Link href="/#how-it-works" className="hover:text-canvas-white">
              How it works
            </Link>
            <Link href="/pricing" className="hover:text-canvas-white">
              Pricing
            </Link>
            <Link href="/dashboard" className="hover:text-canvas-white">
              Dashboard
            </Link>
          </nav>
          <p className="text-caption text-canvas-white/40">
            © {new Date().getFullYear()} Grabistack
          </p>
        </div>
      </Container>
    </footer>
  );
}
