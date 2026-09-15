import {
  ButtonLink,
  CategoryCard,
  Container,
  Pill,
  Section,
} from "@/components/ui";
import { Footer } from "@/components/Footer";
import { NavBar } from "@/components/NavBar";
import { EmailCapture } from "@/components/EmailCapture";
import { HeroVideo } from "@/components/HeroVideo";

const CATEGORIES = [
  {
    tile: "bg-mint-green",
    label: "Pain",
    quote: "“I hate doing this manually every month.”",
    strength: "High signal",
  },
  {
    tile: "bg-soft-violet",
    label: "Request",
    quote: "“Is there a tool that does X?”",
    strength: "Medium-high signal",
  },
  {
    tile: "bg-canary-yellow",
    label: "Spending",
    quote: "“I pay $300/mo for this and it sucks.”",
    strength: "Very high signal",
  },
  {
    tile: "bg-petal-pink",
    label: "Awareness",
    quote: "“I know about X, but it doesn't…”",
    strength: "Medium signal",
  },
];

const STEPS = [
  {
    n: "01",
    title: "Describe your idea",
    body: "One sentence is enough. “AI study planner for university students” works.",
    tile: "bg-soft-violet",
  },
  {
    n: "02",
    title: "We search Reddit",
    body: "Your idea expands into queries across hundreds of subreddits — posts, comments, and replies.",
    tile: "bg-aqua",
  },
  {
    n: "03",
    title: "Every comment scored",
    body: "Each mention is rated for relevance and filed as pain, request, spending, or awareness.",
    tile: "bg-canary-yellow",
  },
  {
    n: "04",
    title: "Get the evidence",
    body: "A public report with the actual quotes, authors, and links. Raw evidence, not a score.",
    tile: "bg-mint-green",
  },
];

export default function LandingPage() {
  return (
    <>
      <NavBar />

      {/* ---- Hero: gradient wash + 84px/900 display headline ---- */}
      <div className="relative overflow-hidden bg-phoenix-wash">
        <Container className="flex flex-col items-center gap-8 pb-16 pt-20 text-center sm:gap-10 sm:pb-20 sm:pt-28">
          <Pill className="bg-canvas-white/80 text-ink rise-in">
            🟢 The Reddit demand engine
          </Pill>

          <h1 className="text-display max-w-[900px] text-balance rise-in">
            Real people.
            <br />
            Real complaints.
            <br />
            <span className="text-phoenix-orange">Real signal.</span>
          </h1>

          <p className="text-body-lg max-w-[560px] text-balance text-ink/70 rise-in">
            Give me your idea. I&apos;ll show you what actual people on Reddit are
            saying about the problem — raw evidence, not manufactured scores.
          </p>

          <div className="flex w-full flex-col items-center gap-3 rise-in">
            <EmailCapture />
            <p className="text-caption text-ink/50">
              Free reports · No card required · Evidence is public
            </p>
          </div>

          <div className="w-full pt-6 rise-in">
            <HeroVideo />
          </div>
        </Container>
      </div>

      {/* ---- What we are NOT (the honesty section) ---- */}
      <Section>
        <Container className="flex flex-col items-center gap-4 text-center">
          <p className="text-eyebrow font-medium uppercase">The anti-pitch</p>
          <h2 className="text-heading-lg max-w-[760px] text-balance">
            Most validators sell you a number. We hand you the thread.
          </h2>
        </Container>
        <Container className="mt-12 grid gap-4 md:grid-cols-3">
          <CategoryCard className="bg-cream-wash">
            <p className="text-caption uppercase text-ash">Not this</p>
            <p className="text-subheading mt-2 text-ash line-through decoration-1">
              “Demand: 78/100”
            </p>
            <p className="text-body-sm mt-3 text-ash">
              A made-up score tells you nothing about who is hurting, or what they
              already pay.
            </p>
          </CategoryCard>
          <CategoryCard className="bg-cream-wash">
            <p className="text-caption uppercase text-ash">Not this</p>
            <p className="text-subheading mt-2 text-ash">“TAM: $4.2B”</p>
            <p className="text-body-sm mt-3 text-ash">
              Market-size math is a bedtime story. Nobody in a TAM spreadsheet ever
              said “I'd pay for this.”
            </p>
          </CategoryCard>
          <CategoryCard className="bg-midnight-indigo">
            <p className="text-caption uppercase text-canvas-white/60">This</p>
            <p className="text-subheading mt-2 text-canvas-white">
              “I pay $300/mo for this and it still misses the mark.”
            </p>
            <p className="text-body-sm mt-3 text-canvas-white/60">
              A real comment from a real person with the problem — linked, dated,
              and upvoted by people like them.
            </p>
          </CategoryCard>
        </Container>
      </Section>

      {/* ---- Evidence categories: pastel taxonomy tiles ---- */}
      <Section className="bg-cream-wash">
        <Container>
          <div className="flex flex-col items-center gap-4 text-center">
            <p className="text-eyebrow font-medium uppercase">What we find</p>
            <h2 className="text-heading-lg max-w-[720px] text-balance">
              Four kinds of evidence. One of them prints money.
            </h2>
            <p className="text-body-lg max-w-[560px] text-ash">
              Spending mentions are 10x more valuable than complaints — someone
              naming what they already pay is a pre-qualified customer.
            </p>
          </div>

          <div className="mt-12 grid gap-4 sm:grid-cols-2 lg:grid-cols-4">
            {CATEGORIES.map((c) => (
              <CategoryCard key={c.label} className={`${c.tile} flex flex-col gap-3`}>
                <div className="flex items-center justify-between">
                  <h3 className="text-2xl font-normal">{c.label}</h3>
                  <Pill className="bg-canvas-white/70 text-ink">{c.strength}</Pill>
                </div>
                <p className="text-body-sm text-ink/80">{c.quote}</p>
              </CategoryCard>
            ))}
          </div>
        </Container>
      </Section>

      {/* ---- How it works ---- */}
      <Section id="how-it-works">
        <Container>
          <div className="flex flex-col items-center gap-4 text-center">
            <p className="text-eyebrow font-medium uppercase">How it works</p>
            <h2 className="text-heading-lg max-w-[640px] text-balance">
              From one sentence to public evidence in about a minute.
            </h2>
          </div>

          <div className="mt-12 grid gap-4 sm:grid-cols-2">
            {STEPS.map((s) => (
              <CategoryCard key={s.n} className={`${s.tile} flex flex-col gap-2`}>
                <span className="text-caption font-medium">{s.n}</span>
                <h3 className="text-2xl font-normal">{s.title}</h3>
                <p className="text-body-sm text-ink/80">{s.body}</p>
              </CategoryCard>
            ))}
          </div>

          <div className="mt-10 flex justify-center">
            <ButtonLink href="/new">Validate an idea now</ButtonLink>
          </div>
        </Container>
      </Section>

      {/* ---- Testimonial: dark panel per design ---- */}
      <section className="bg-charcoal py-20 sm:py-28">
        <Container>
          <div className="flex flex-col items-center gap-4 text-center">
            <p className="text-eyebrow font-medium uppercase text-canvas-white/50">
              Founders talk
            </p>
            <h2 className="text-heading text-balance text-canvas-white">
              “It killed my idea in four minutes.
              <br className="hidden sm:block" />
              Best four minutes I ever spent.”
            </h2>
          </div>

          <div className="mt-12 grid gap-4 md:grid-cols-3">
            {[
              {
                quote:
                  "I was three weeks into building before Grabistack showed me eleven threads of people begging for exactly this. Pivoted the wedge the same day.",
                name: "Maya R.",
                role: "Fintech founder, Berlin",
              },
              {
                quote:
                  "The spending cluster alone was worth it. Watching people name their current stack — with prices — beats any survey I've ever run.",
                name: "Tom H.",
                role: "Indie hacker",
              },
              {
                quote:
                  "Sent the public report to my co-founder instead of writing a pitch doc. We agreed in an hour.",
                name: "Priya S.",
                role: "Technical co-founder",
              },
            ].map((t) => (
              <figure
                key={t.name}
                className="flex flex-col justify-between gap-6 rounded-xl bg-charcoal p-5 shadow-subtle"
              >
                <blockquote className="text-body-sm leading-relaxed text-canvas-white/90">
                  {t.quote}
                </blockquote>
                <figcaption className="flex items-center gap-3">
                  <span className="flex h-8 w-8 items-center justify-center rounded-full bg-soft-violet text-caption font-medium text-ink">
                    {t.name[0]}
                  </span>
                  <span>
                    <span className="block text-body-sm text-canvas-white">
                      {t.name}
                    </span>
                    <span className="block text-caption text-canvas-white/50">
                      {t.role}
                    </span>
                  </span>
                </figcaption>
              </figure>
            ))}
          </div>
        </Container>
      </section>

      {/* ---- Pricing preview ---- */}
      <Section>
        <Container className="flex flex-col items-center gap-4 text-center">
          <p className="text-eyebrow font-medium uppercase">Pricing</p>
          <h2 className="text-heading-lg text-balance">
            Start free. Upgrade when the evidence works.
          </h2>
          <div className="mt-6 flex flex-wrap items-center justify-center gap-6">
            <ButtonLink href="/pricing" variant="primary">
              See full pricing
            </ButtonLink>
            <ButtonLink href="/sign-up" variant="ghost-light">
              Create free account
            </ButtonLink>
          </div>
        </Container>
      </Section>

      <Footer />
    </>
  );
}
