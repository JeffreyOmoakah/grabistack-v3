import Link from "next/link";
import type { ComponentProps, ReactNode } from "react";

// ---- Layout ----

export function Container({
  children,
  className = "",
}: {
  children: ReactNode;
  className?: string;
}) {
  return (
    <div className={`mx-auto w-full max-w-[1200px] px-5 sm:px-8 ${className}`}>
      {children}
    </div>
  );
}

export function Section({
  children,
  className = "",
  id,
}: {
  children: ReactNode;
  className?: string;
  id?: string;
}) {
  return (
    <section id={id} className={`py-20 sm:py-28 ${className}`}>
      {children}
    </section>
  );
}

// ---- Buttons (radius 8px, padding 12px 16px, weight 400 — per design) ----

type ButtonVariant = "primary" | "neutral" | "ghost-light" | "ghost-dark" | "white";

const buttonStyles: Record<ButtonVariant, string> = {
  primary: "bg-ink text-canvas-white hover:bg-charcoal",
  neutral: "bg-pearl text-ink hover:bg-stone/40",
  "ghost-light": "bg-transparent text-ink/60 hover:bg-pearl hover:text-ink",
  "ghost-dark": "bg-transparent text-canvas-white/60 hover:text-canvas-white",
  white: "bg-canvas-white text-ink hover:bg-cream-wash",
};

function buttonClass(variant: ButtonVariant, className = "") {
  return `inline-flex items-center justify-center gap-2 rounded-lg px-4 py-3 text-body font-normal transition-colors duration-200 cursor-pointer ${buttonStyles[variant]} ${className}`;
}

export function Button({
  variant = "primary",
  className,
  ...props
}: ComponentProps<"button"> & { variant?: ButtonVariant }) {
  return <button className={buttonClass(variant, className)} {...props} />;
}

export function ButtonLink({
  variant = "primary",
  className,
  ...props
}: ComponentProps<typeof Link> & { variant?: ButtonVariant }) {
  return <Link className={buttonClass(variant, className)} {...props} />;
}

// ---- Input (height 48px, radius 12px, hairline border — per design) ----

export function Input({
  className,
  ...props
}: ComponentProps<"input">) {
  return (
    <input
      className={`h-12 w-full rounded-xl border border-hairline bg-canvas-white px-4 text-body text-ink placeholder:text-ash outline-none transition-shadow focus:shadow-subtle ${className ?? ""}`}
      {...props}
    />
  );
}

export function Textarea({
  className,
  ...props
}: ComponentProps<"textarea">) {
  return (
    <textarea
      className={`w-full rounded-xl border border-hairline bg-canvas-white px-4 py-3 text-body sm:text-body-sm text-ink placeholder:text-ash outline-none transition-shadow focus:shadow-subtle ${className ?? ""}`}
      {...props}
    />
  );
}

// ---- Badges ----

export function Pill({
  children,
  className = "",
}: {
  children: ReactNode;
  className?: string;
}) {
  return (
    <span
      className={`inline-flex items-center gap-1.5 rounded-full px-3 py-1 text-caption ${className}`}
    >
      {children}
    </span>
  );
}

const demandStyles: Record<string, string> = {
  Strong: "bg-mint-green text-ink",
  Moderate: "bg-canary-yellow text-ink",
  Limited: "bg-petal-pink text-ink",
  Niche: "bg-soft-violet text-ink",
};

export function DemandBadge({ signal }: { signal?: string }) {
  if (!signal) return null;
  const style = demandStyles[signal] ?? "bg-pearl text-ink";
  return <Pill className={style}>{signal} demand</Pill>;
}

export function StatusBadge({ status }: { status: string }) {
  const style =
    status === "completed"
      ? "bg-mint-green text-ink"
      : status === "processing" || status === "pending"
        ? "bg-canary-yellow text-ink"
        : status === "failed"
          ? "bg-charcoal text-canvas-white"
          : "bg-pearl text-ink";
  return <Pill className={style}>{status}</Pill>;
}

// ---- Cards ----

export function Card({
  children,
  className = "",
}: {
  children: ReactNode;
  className?: string;
}) {
  return (
    <div
      className={`rounded-xl border border-hairline bg-canvas-white p-5 ${className}`}
    >
      {children}
    </div>
  );
}

export function CategoryCard({
  children,
  className = "",
}: {
  children: ReactNode;
  className?: string;
}) {
  // Flat pastel fill, radius 12px, padding 16px 20px, no shadow — color IS the elevation
  return <div className={`rounded-xl p-5 ${className}`}>{children}</div>;
}

export function ArrowLeftIcon({ className = "" }: { className?: string }) {
  return (
    <svg
      className={className}
      viewBox="0 0 16 16"
      fill="none"
      stroke="currentColor"
      strokeWidth="1.5"
      strokeLinecap="round"
      strokeLinejoin="round"
      aria-hidden
    >
      <path d="M10 3 5 8l5 5" />
      <path d="M5 8h9" />
    </svg>
  );
}
