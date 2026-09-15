import type { EvidenceCluster, EvidenceComment, PipelineStep } from "@/lib/types";
import { CATEGORY_META, PIPELINE_STEPS } from "@/lib/types";
import { CategoryCard, Pill } from "./ui";

const redditOrange = "#FF4500";

function UpvoteIcon() {
  return (
    <svg width="12" height="12" viewBox="0 0 16 16" fill={redditOrange} aria-hidden>
      <path d="M8 2l5.5 6h-3v6h-5V8h-3L8 2z" />
    </svg>
  );
}

function QuoteMark() {
  return (
    <span className="text-subheading leading-none text-ink/20" aria-hidden>
      “
    </span>
  );
}

export function EvidenceClusterCard({ cluster }: { cluster: EvidenceCluster }) {
  const meta = CATEGORY_META[cluster.category] ?? {
    tile: "bg-cream-wash",
    label: cluster.label,
    description: "",
  };

  return (
    <CategoryCard className={meta.tile}>
      <div className="mb-4 flex items-baseline justify-between gap-3">
        <div>
          <h3 className="text-2xl font-normal">{meta.label}</h3>
          <p className="text-caption mt-1 text-ink/60">{meta.description}</p>
        </div>
        <span className="text-caption whitespace-nowrap text-ink/60">
          {cluster.count} found
        </span>
      </div>

      <div className="flex flex-col gap-3">
        {cluster.comments.map((c, i) => (
          <EvidenceItem key={i} comment={c} />
        ))}
      </div>
    </CategoryCard>
  );
}

function EvidenceItem({ comment }: { comment: EvidenceComment }) {
  return (
    <figure className="rounded-lg border border-hairline bg-canvas-white/80 p-4">
      <blockquote className="text-body-sm text-ink/90">
        <QuoteMark /> {comment.body}
      </blockquote>
      <figcaption className="mt-3 flex flex-wrap items-center gap-x-3 gap-y-1 text-caption text-ash">
        <span className="font-medium text-ink/70">u/{comment.author}</span>
        <a
          href={comment.permalink}
          target="_blank"
          rel="noopener noreferrer"
          className="underline decoration-stone underline-offset-2 hover:text-ink"
        >
          r/{comment.subreddit}
        </a>
        <span className="inline-flex items-center gap-1">
          <UpvoteIcon /> {comment.score}
        </span>
      </figcaption>
    </figure>
  );
}

// ---- Pipeline progress (status page) ----

export function StepProgress({
  currentStep,
  error,
}: {
  currentStep?: string;
  error?: string;
}) {
  const activeIndex = (() => {
    if (error) return -1;
    const idx = PIPELINE_STEPS.findIndex((s) => s.key === currentStep);
    return idx === -1 ? PIPELINE_STEPS.length - 1 : idx;
  })();

  return (
    <ol className="flex flex-col gap-3">
      {PIPELINE_STEPS.map((step, i) => {
        const done = !error && i < activeIndex;
        const active = !error && i === activeIndex;
        const failed = !!error && i === activeIndex;
        return (
          <li
            key={step.key}
            className={`flex items-start gap-3 rounded-xl border p-4 transition-colors ${
              failed
                ? "border-hairline bg-petal-pink/60"
                : active
                  ? "border-hairline bg-cream-wash"
                  : done
                    ? "border-hairline bg-canvas-white"
                    : "border-transparent opacity-50"
            }`}
          >
            <span
              className={`mt-0.5 inline-flex h-6 w-6 shrink-0 items-center justify-center rounded-full text-caption ${
                failed
                  ? "bg-charcoal text-canvas-white"
                  : done
                    ? "bg-mint-green text-ink"
                    : active
                      ? "bg-ink text-canvas-white"
                      : "bg-pearl text-ash"
              }`}
            >
              {failed ? "!" : done ? "✓" : i + 1}
            </span>
            <div>
              <p className="text-body-sm text-ink">{step.label}</p>
              <p className="text-caption mt-0.5 text-ash">
                {failed ? error : step.blurb}
              </p>
            </div>
            {active && (
              <Pill className="ml-auto bg-canary-yellow text-ink">working…</Pill>
            )}
          </li>
        );
      })}
    </ol>
  );
}
