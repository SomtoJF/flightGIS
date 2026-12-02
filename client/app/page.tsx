"use client";

import { useState } from "react";
import Chat from "@/components/chat";
import MapControls from "@/components/map-controls";
import MapView from "@/components/map-view";
import type { RouteMap } from "@/lib/chat-route";
import {
  ResizableHandle,
  ResizablePanel,
  ResizablePanelGroup,
} from "@/components/ui/resizable";

export default function Home() {
  const [level, setLevel] = useState(10);
  const [routeMap, setRouteMap] = useState<RouteMap | null>(null);

  return (
    <main className="h-dvh overflow-y-auto p-3 sm:p-4">
      <ResizablePanelGroup
        orientation="horizontal"
        className="max-md:grid! max-md:h-auto! max-md:min-h-full max-md:gap-3 sm:max-md:gap-4 md:min-h-[22rem]"
      >
        <ResizablePanel
          id="map-panel"
          defaultSize="66.67%"
          minSize="30%"
          className="grid min-w-0"
        >
          <section className="relative isolate min-h-[max(22rem,55dvh)] overflow-hidden rounded-xl md:min-h-[22rem]">
            <div className="absolute inset-0">
              <MapView level={level} onLevelChange={setLevel} routeMap={routeMap} />
            </div>
            <MapControls zoom={level} onZoomChange={setLevel} />
          </section>
        </ResizablePanel>
        <ResizableHandle
          withHandle
          aria-label="Resize map and chat panels"
          className="w-4 shrink-0 rounded-md bg-transparent max-md:hidden!"
        />
        <ResizablePanel
          id="chat-panel"
          defaultSize="33.33%"
          minSize="22%"
          className="grid min-w-0 md:min-h-0"
        >
          <Chat onRouteMapChange={setRouteMap} />
        </ResizablePanel>
      </ResizablePanelGroup>
    </main>
  );
}
