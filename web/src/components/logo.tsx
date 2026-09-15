export function Logo({ dark = false }: { dark?: boolean }) {
  return (
    <span
      className={`inline-flex items-center gap-2 rounded-xl py-1.5 pl-2 pr-3.5 ${
        dark ? "bg-ink text-canvas-white" : "bg-canvas-white text-ink shadow-subtle"
      }`}
    >
      <Mark />
      <span className="text-body-sm font-medium tracking-tight">Grabistack</span>
    </span>
  );
}

function Mark() {
  // Stacked-evidence mark: three offset bars with an orange spark
  return (
    <span className="relative inline-flex h-6 w-6 items-center justify-center rounded-md bg-petal-pink">
      <span className="absolute h-[3px] w-3.5 rounded-full bg-ink" style={{ top: 6 }} />
      <span
        className="absolute h-[3px] w-3.5 rounded-full bg-ink"
        style={{ top: 10, left: 9 }}
      />
      <span
        className="absolute h-[3px] w-2.5 rounded-full bg-phoenix-orange"
        style={{ top: 14 }}
      />
    </span>
  );
}
