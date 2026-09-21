/**
 * Grabistack identity — "stacked evidence + spark".
 *
 * The mark is three stacked layers (the evidence stack pulled from Reddit)
 * on the petal-pink tile. The top layer is phoenix orange and lifted
 * up-right: the spark of signal rising off the pile. Drawn as a real SVG
 * (not positioned spans) so it stays crisp at any size and can be exported
 * as the favicon (src/app/icon.svg — keep the two in sync).
 */

export function LogoMark({ size = 24 }: { size?: number }) {
  return (
    <svg
      width={size}
      height={size}
      viewBox="0 0 32 32"
      fill="none"
      aria-hidden
      focusable="false"
    >
      <rect width="32" height="32" rx="8" fill="#FFD7F0" />
      <rect x="9" y="6" width="16" height="4.5" rx="2.25" fill="#E8400D" />
      <rect x="7" y="13.75" width="18" height="4.5" rx="2.25" fill="#111111" />
      <rect x="7" y="21.5" width="12" height="4.5" rx="2.25" fill="#111111" />
    </svg>
  );
}

export function Logo({ dark = false }: { dark?: boolean }) {
  return (
    <span
      className={`inline-flex items-center gap-2 rounded-xl py-1.5 pl-2 pr-3.5 ${
        dark ? "bg-ink text-canvas-white" : "bg-canvas-white text-ink shadow-subtle"
      }`}
    >
      <LogoMark />
      <span className="text-body-sm font-medium tracking-tight">Grabistack</span>
    </span>
  );
}
