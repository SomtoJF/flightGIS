"use client";

import { useCallback, useState } from "react";
import MapView from "@/components/map-view";
import { Slider } from "@/components/ui/slider";

const MIN_LEVEL = 1;
const MAX_LEVEL = 22;

export default function Home() {
  const [level, setLevel] = useState(10);
  const handleLevelChange = useCallback((nextLevel: number) => {
    setLevel(nextLevel);
  }, []);

  return (
    <main className="map-page">
      <MapView level={level} onLevelChange={handleLevelChange} />

      <section
        className="fixed bottom-4 left-4 z-10 grid w-8 justify-items-center gap-2 bg-transparent p-0 shadow-none sm:bottom-24 sm:left-6"
        aria-label="Map controls"
      >
        <button
          className="grid size-8 place-items-center rounded-lg border border-neutral-300 bg-white text-xl leading-none text-neutral-900 enabled:cursor-pointer disabled:cursor-not-allowed disabled:opacity-45"
          type="button"
          aria-label="Zoom in"
          disabled={level >= MAX_LEVEL}
          onClick={() => handleLevelChange(Math.min(MAX_LEVEL, level + 1))}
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
          className="grid size-8 place-items-center rounded-lg border border-neutral-300 bg-white text-xl leading-none text-neutral-900 enabled:cursor-pointer disabled:cursor-not-allowed disabled:opacity-45"
          type="button"
          aria-label="Zoom out"
          disabled={level <= MIN_LEVEL}
          onClick={() => handleLevelChange(Math.max(MIN_LEVEL, level - 1))}
        >
          −
        </button>
      </section>
    </main>
  );
}
