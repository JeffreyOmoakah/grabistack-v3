"use client";

import { useState } from "react";

export function HeroVideo() {
  const [playing, setPlaying] = useState(false);

  return (
    <div className="relative aspect-video w-full overflow-hidden rounded-xl bg-[#000000]">
      {/* Sample report preview frame — replaced by a real product video later */}
      <div className="absolute inset-0 flex flex-col gap-4 p-6 sm:p-10">
        <div className="flex flex-wrap items-center gap-3">
          <span className="rounded-lg bg-mint-green px-3 py-1 text-caption text-ink">
            Strong demand
          </span>
          <span className="text-caption text-canvas-white/50">
            34 discussions · r/uoguelph · r/Purdue · r/SideProject
          </span>
        </div>
        <div className="flex flex-col gap-2">
          <div className="h-3 w-3/4 rounded-full bg-canvas-white/20" />
          <div className="h-3 w-2/3 rounded-full bg-canvas-white/15" />
          <div className="h-3 w-1/2 rounded-full bg-canvas-white/10" />
        </div>
        {/* Three side-by-side tiles are cramped and clipped inside the 16:9
            frame on phones — show them only once there's room. */}
        <div className="mt-2 hidden sm:grid sm:grid-cols-3 sm:gap-3">
          <div className="rounded-lg bg-canary-yellow/90 p-3 text-caption text-ink">
            “I pay $300/mo for this”
          </div>
          <div className="rounded-lg bg-mint-green/90 p-3 text-caption text-ink">
            “Every planner gets abandoned”
          </div>
          <div className="rounded-lg bg-soft-violet/90 p-3 text-caption text-ink">
            “Is there a tool for…?”
          </div>
        </div>
      </div>

      {!playing && (
        <button
          onClick={() => setPlaying(true)}
          aria-label="Play demo video"
          className="absolute inset-0 m-auto flex h-16 w-16 cursor-pointer items-center justify-center rounded-full bg-canvas-white/95 shadow-raised transition-transform hover:scale-105"
        >
          <svg width="20" height="20" viewBox="0 0 20 20" aria-hidden>
            <path d="M6 4l10 6-10 6V4z" fill="#111111" />
          </svg>
        </button>
      )}
      {playing && (
        <div className="absolute inset-0 flex items-center justify-center bg-black/60">
          <p className="text-body-sm text-canvas-white/70">
            Demo video coming soon — this is a sample report preview.
          </p>
        </div>
      )}
    </div>
  );
}
