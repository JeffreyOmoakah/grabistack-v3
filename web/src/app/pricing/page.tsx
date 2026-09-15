import type { Metadata } from "next";
import { ButtonLink, CategoryCard, Container, Pill, Section } from "@/components/ui";
import { Footer } from "@/components/Footer";
import { NavBar } from "@/components/NavBar";

export const metadata: Metadata = {
  title: "Pricing",
  description:
    "Start free with 1 validation a day. Pro unlocks 100 validations a month, re-validation and comparisons.",
};

const TIERS = [
  {
    name: "Free",
    price: "$0",
    cadence: "forever",
    blurb: "For testing the waters.",
    features: [
      "1 validation per day",
      "Full public reports",
      "Shareable report links",
      "Raw evidence, always",
    ],
    cta: "Start free",
    href: "/sign-up",
    tile: "bg-cream-wash",
    highlight: false,
  },
  {
    name: "Pro",
    price: "$9",
    cadence: "per month",
    blurb: "For founders validating seriously.",
    features: [
      "100 validations per month",
      "Re-validate for fresh discussions",
      "Side-by-side idea comparison",
      "Full validation history",
      "Priority pipeline",
    ],
    cta: "Get Pro",
    href: "/sign-up?plan=pro",
    tile: "bg-midnight-indigo",
    highlight: true,
  },
  {
    name: "Team",
    price: "$29",
    cadence: "per month",
    blurb: "For studios and research teams.",
    features: [
      "Everything in Pro",
      "Multi-seat workspace",
      "API access (coming soon)",
      "Shared validation library",
    ],
    cta: "Get Team",
    href: "/sign-up?plan=team",
    tile: "bg-cream-wash",
    highlight: false,
  },
];

export default function PricingPage() {
  return (
    <>
      <NavBar />
      <Section>
        <Container>
          <div className="flex flex-col items-center gap-4 text-center">
            <p className="text-eyebrow font-medium uppercase">Pricing</p>
            <h1 className="text-heading-lg text-balance">
              Evidence is cheap. Wrong ideas are not.
            </h1>
            <p className="text-body-lg max-w-[520px] text-ash">
              Every plan gets the same raw Reddit evidence. Paid tiers just remove the
              limits and add research tools.
            </p>
          </div>

          <div className="mt-14 grid gap-4 lg:grid-cols-3">
            {TIERS.map((t) => (
              <CategoryCard
                key={t.name}
                className={`${t.tile} flex flex-col ${
                  t.highlight ? "shadow-raised lg:-translate-y-3" : ""
                }`}
              >
                <div className="flex items-center justify-between">
                  <h2 className="text-2xl font-normal">{t.name}</h2>
                  {t.highlight && (
                    <Pill className="bg-phoenix-orange text-canvas-white">
                      Most popular
                    </Pill>
                  )}
                </div>
                <div className="mt-4 flex items-baseline gap-2">
                  <span
                    className={`text-heading-sm ${
                      t.highlight ? "text-canvas-white" : ""
                    }`}
                  >
                    {t.price}
                  </span>
                  <span
                    className={
                      t.highlight ? "text-caption text-canvas-white/60" : "text-caption text-ash"
                    }
                  >
                    {t.cadence}
                  </span>
                </div>
                <p
                  className={`mt-1 text-body-sm ${
                    t.highlight ? "text-canvas-white/60" : "text-ash"
                  }`}
                >
                  {t.blurb}
                </p>

                <ul
                  className={`mt-6 flex flex-col gap-2.5 text-body-sm ${
                    t.highlight ? "text-canvas-white/90" : ""
                  }`}
                >
                  {t.features.map((f) => (
                    <li key={f} className="flex items-start gap-2">
                      <span
                        className={`mt-0.5 inline-block h-1.5 w-1.5 shrink-0 rounded-full ${
                          t.highlight ? "bg-phoenix-orange" : "bg-ink/40"
                        }`}
                      />
                      {f}
                    </li>
                  ))}
                </ul>

                <div className="mt-auto pt-8">
                  <ButtonLink
                    href={t.href}
                    variant={t.highlight ? "white" : "primary"}
                    className="w-full"
                  >
                    {t.cta}
                  </ButtonLink>
                </div>
              </CategoryCard>
            ))}
          </div>

          <p className="mt-10 text-center text-caption text-ash">
            Checkout is hosted by Polar.sh — we never see your card. Cancel anytime.
          </p>
        </Container>
      </Section>
      <Footer />
    </>
  );
}
