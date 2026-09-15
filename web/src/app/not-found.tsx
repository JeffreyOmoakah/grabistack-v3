import { ButtonLink, Container } from "@/components/ui";

export default function NotFound() {
  return (
    <main className="flex min-h-screen items-center justify-center bg-cream-wash">
      <Container className="flex max-w-md flex-col items-center gap-4 text-center">
        <span className="text-display text-ink/10">404</span>
        <h1 className="text-heading-sm">No signal here</h1>
        <p className="text-body-sm text-ash">
          This page (or report) doesn&apos;t exist. The evidence you&apos;re looking
          for may have been removed.
        </p>
        <ButtonLink href="/">Back to home</ButtonLink>
      </Container>
    </main>
  );
}
