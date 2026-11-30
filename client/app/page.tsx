"use client";

import { useState } from "react";
import MapControls from "@/components/map-controls";
import MapView from "@/components/map-view";

export default function Home() {
  const [level, setLevel] = useState(10);

  return (
    <main className="h-dvh overflow-y-auto p-3 sm:p-4">
      <div className="grid min-h-full gap-3 sm:gap-4 md:grid-cols-[minmax(0,2fr)_minmax(0,1fr)]">
        <section className="relative isolate min-h-[max(22rem,55dvh)] overflow-hidden rounded-xl md:min-h-[22rem]">
          <MapView level={level} onLevelChange={setLevel} />
          <MapControls zoom={level} onZoomChange={setLevel} />
        </section>
        <div className="min-h-56 rounded-xl border" aria-hidden="true" />
      </div>
    </main>
  );
}
