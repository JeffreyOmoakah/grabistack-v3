import type { Metadata } from "next";
import { notFound } from "next/navigation";
import { ButtonLink, Container, DemandBadge, Pill } from "@/components/ui";
import { EvidenceClusterCard } from "@/components/evidence";
import { getPublicReport } from "@/lib/api";

type Params = { params: Promise<{ id: string }> };

// Revalidate hourly — reports are immutable once generated
export const revalidate = 3600;

export async function generateMetadata({ params }: Params): Promise<Metadata> {
  const { id } = await params;
  try {
    const report = await getPublicReport(id);
    const title = `${report.idea} — Reddit demand report`;
    const description = `${report.total_discussions} Reddit discussions analyzed. Demand signal: ${report.demand_signal}. Raw evidence, real quotes, no scores.`;
    return {
      title,
      description,
      openGraph: { title, description, type: "article" },
      twitter: { card: "summary_large_image", title, description },
    };
  } catch {
    return { title: "Report" };
  }
}

export default async function ReportPage({ params }: Params) {
  const { id } = await params;

  let report;
  try {
    report = await getPublicReport(id);
  } catch {
    notFound();
  }

  // The Go API normally guarantees arrays, but rows persisted by older
  // builds can carry JSON null for the list fields (nil slices marshal as
  // null — that crashed this page with a 500). Default here so a malformed
  // or stale payload can never break SSR again.
  report.key_findings ??= [];
  report.spending_evidence ??= [];
  report.pain_points ??= [];
  report.evidence_clusters ??= [];

  const spendable = report.spending_evidence.length > 0;
  // The seeded showcase report has no backing user session; its secondary
  // CTA points at the public compare experience instead of a private
  // validation-status page that would redirect to sign-in.
  const seeded = id.startsWith("val_demo");

  return (
    <main>
      {/* ---- Report header ---- */}
      <div className="border-b border-hairline bg-cream-wash">
        <Container className="flex flex-col gap-6 py-14 sm:py-16">
          <div className="flex flex-wrap items-center gap-2">
            <DemandBadge signal={report.demand_signal} />
            <Pill className="bg-canvas-white text-ink shadow-subtle">
              {report.total_discussions} discussions
            </Pill>
            <Pill className="bg-canvas-white text-ink shadow-subtle">
              Public report
            </Pill>
          </div>

          <h1 className="text-heading max-w-[820px] text-balance">{report.idea}</h1>

          <p className="text-body-sm text-ash">
            Generated{" "}
            {new Date(report.created_at).toLocaleDateString(undefined, {
              year: "numeric",
              month: "long",
              day: "numeric",
            })}{" "}
            · Evidence from Reddit · No auth required
          </p>

          <div className="flex flex-wrap gap-3">
            <ButtonLink href="/new">Validate your own idea</ButtonLink>
            {seeded ? (
              <ButtonLink href="/compare" variant="neutral">
                See it compared
              </ButtonLink>
            ) : (
              <ButtonLink href={`/validations/${report.validation_id}`} variant="neutral">
                Validation status
              </ButtonLink>
            )}
          </div>
        </Container>
      </div>

      {/* ---- Verdict + summary ---- */}
      <Container className="grid gap-4 py-14 lg:grid-cols-3">
        <div className="rounded-xl bg-midnight-indigo p-6 sm:p-8 lg:col-span-1">
          <p className="text-eyebrow font-medium uppercase text-canvas-white/50">
            Verdict
          </p>
          <h2 className="text-subheading mt-3 text-canvas-white">{report.verdict}</h2>
          <div className="mt-6 flex flex-col gap-2">
            <p className="text-caption uppercase text-canvas-white/50">Key findings</p>
            {report.key_findings.map((f, i) => (
              <p key={i} className="text-body-sm text-canvas-white/85">
                — {f}
              </p>
            ))}
          </div>
        </div>

        <div className="flex flex-col gap-4 lg:col-span-2">
          <div className="rounded-xl border border-hairline bg-canvas-white p-6 sm:p-8">
            <p className="text-eyebrow font-medium uppercase text-ash">
              Pattern analysis
            </p>
            <p className="text-body-lg mt-4 leading-relaxed text-ink/90">
              {report.ai_summary}
            </p>
          </div>

          {spendable && (
            <div className="rounded-xl bg-canary-yellow p-6 sm:p-8">
              <p className="text-eyebrow font-medium uppercase text-ink/60">
                Spending evidence — pre-qualified customers
              </p>
              <ul className="mt-4 flex flex-col gap-2">
                {report.spending_evidence.map((s, i) => (
                  <li key={i} className="text-body-sm text-ink/90">
                    {s}
                  </li>
                ))}
              </ul>
            </div>
          )}

          {report.pain_points.length > 0 && (
            <div className="rounded-xl bg-mint-green p-6 sm:p-8">
              <p className="text-eyebrow font-medium uppercase text-ink/60">
                Pain points
              </p>
              <ul className="mt-4 flex flex-col gap-2">
                {report.pain_points.map((p, i) => (
                  <li key={i} className="text-body-sm text-ink/90">
                    {p}
                  </li>
                ))}
              </ul>
            </div>
          )}
        </div>
      </Container>

      {/* ---- Evidence clusters ---- */}
      <div className="bg-cream-wash">
        <Container className="py-14">
          <div className="flex flex-col gap-3">
            <p className="text-eyebrow font-medium uppercase text-ash">
              The evidence
            </p>
            <h2 className="text-heading-sm text-balance">
              Every claim above, in the commenters&apos; own words.
            </h2>
          </div>

          <div className="mt-8 grid items-start gap-4 lg:grid-cols-2">
            {report.evidence_clusters.map((cluster) => (
              <EvidenceClusterCard key={cluster.category} cluster={cluster} />
            ))}
          </div>

          <p className="mt-8 text-caption text-ash">
            Quotes are shown as posted on Reddit. Scores are upvotes at capture time.
          </p>
        </Container>
      </div>
    </main>
  );
}
