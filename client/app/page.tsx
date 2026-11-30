"use client";

import { useCallback, useState } from "react";
import { ChevronDown, ChevronUp } from "lucide-react";
import MapView from "@/components/map-view";
import { Slider } from "@/components/ui/slider";

const MIN_LEVEL = 1;
const MAX_LEVEL = 22;

export default function Home() {
  const [level, setLevel] = useState(10);
  const [controlsExpanded, setControlsExpanded] = useState(true);
  const handleLevelChange = useCallback((nextLevel: number) => {
    setLevel(nextLevel);
  }, []);

  return (
    <main className="h-dvh overflow-y-auto p-3 sm:p-4">
      <div className="grid min-h-full gap-3 sm:gap-4 md:grid-cols-[minmax(0,2fr)_minmax(0,1fr)]">
        <section className="relative isolate min-h-[max(22rem,55dvh)] overflow-hidden rounded-xl md:min-h-[22rem]">
          <MapView level={level} onLevelChange={handleLevelChange} />

          <section
            className="absolute bottom-8 left-4 z-10 grid w-28 justify-items-center gap-2 rounded-2xl border border-white/60 bg-white/75 p-2.5 text-neutral-900 shadow-lg backdrop-blur-md"
            aria-label="Map controls"
          >
            <button
              className="flex w-full items-center justify-between gap-1 rounded-md px-1 py-0.5 text-xs font-semibold"
              type="button"
              aria-expanded={controlsExpanded}
              aria-controls="map-zoom-control-content"
              aria-label={`${controlsExpanded ? "Collapse" : "Expand"} zoom controls`}
              onClick={() => setControlsExpanded((expanded) => !expanded)}
            >
              <span>Zoom {level.toFixed(1)}</span>
              {controlsExpanded ? (
                <ChevronDown aria-hidden="true" className="size-4" />
              ) : (
                <ChevronUp aria-hidden="true" className="size-4" />
              )}
            </button>
            <div
              id="map-zoom-control-content"
              className={`grid justify-items-center gap-2 ${controlsExpanded ? "" : "hidden"}`}
            >
              <button
                className="grid size-8 place-items-center rounded-lg border border-neutral-300 bg-white/90 text-xl leading-none text-neutral-900 enabled:cursor-pointer disabled:cursor-not-allowed disabled:opacity-45"
                type="button"
                aria-label="Zoom in"
                disabled={level >= MAX_LEVEL}
                onClick={() =>
                  handleLevelChange(Math.min(MAX_LEVEL, level + 1))
                }
              >
                +
              </button>
              <Slider
                className="h-40 w-5"
                min={MIN_LEVEL}
                max={MAX_LEVEL}
                step={0.1}
                value={level}
                onValueChange={handleLevelChange}
                orientation="vertical"
              />
              <button
                className="grid size-8 place-items-center rounded-lg border border-neutral-300 bg-white/90 text-xl leading-none text-neutral-900 enabled:cursor-pointer disabled:cursor-not-allowed disabled:opacity-45"
                type="button"
                aria-label="Zoom out"
                disabled={level <= MIN_LEVEL}
                onClick={() =>
                  handleLevelChange(Math.max(MIN_LEVEL, level - 1))
                }
              >
                −
              </button>
            </div>
          </section>
        </section>
        <div className="min-h-56 rounded-xl border" aria-hidden="true" />
      </div>
    </main>
  );
}
