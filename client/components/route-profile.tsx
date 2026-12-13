"use client";

import { useEffect, useRef } from "react";
import type { FlightRoute, RouteTerrainSample } from "@/lib/chat-route";

const width = 720;
const height = 156;
const inset = 4;

function ElevationPlot({ samples }: { samples: RouteTerrainSample[] }) {
  const canvas = useRef<HTMLCanvasElement>(null);
  const distance = samples.at(-1)?.toMeters ?? 0;
  let low = Infinity;
  let high = -Infinity;
  for (const sample of samples) {
    if (sample.surfaceMinFt !== undefined) low = Math.min(low, sample.surfaceMinFt);
    if (sample.surfaceMaxFt !== undefined) high = Math.max(high, sample.flightMaxFt ?? sample.surfaceMaxFt);
  }
  const hasFlightLine = samples.some((sample) => sample.flightMaxFt !== undefined);
  const hasGaps = samples.some((sample) => sample.surfaceMaxFt === undefined);

  useEffect(() => {
    const context = canvas.current?.getContext("2d");
    if (!context || !distance || !Number.isFinite(low) || !Number.isFinite(high)) return;
    const x = (meters: number) => (meters / distance) * width;
    const y = (feet: number) => height - inset - ((feet - low) / Math.max(1, high - low)) * (height - 2 * inset);
    context.clearRect(0, 0, width, height);

    for (const sample of samples) {
      const from = x(sample.fromMeters);
      const to = x(sample.toMeters);
      const span = Math.max(1, to - from);
      if (sample.surfaceMaxFt === undefined || sample.surfaceMinFt === undefined) {
        context.fillStyle = "#d9770650";
        context.fillRect(from, 0, span, height);
        continue;
      }
      context.fillStyle = "#78716c40";
      context.fillRect(from, y(sample.surfaceMaxFt), span, height - y(sample.surfaceMaxFt));
      context.fillStyle = "#78716c";
      context.fillRect(from, y(sample.surfaceMaxFt), span, Math.max(2, y(sample.surfaceMinFt) - y(sample.surfaceMaxFt)));
      if (sample.flightMaxFt !== undefined && sample.flightMinFt !== undefined) {
        context.fillStyle = "#2563eb";
        context.fillRect(from, y(sample.flightMaxFt), span, Math.max(3, y(sample.flightMinFt) - y(sample.flightMaxFt)));
      }
    }
  }, [samples, distance, low, high]);

  if (!distance || !Number.isFinite(low) || !Number.isFinite(high)) return null;
  return (
    <figure className="mt-2">
      <div className="flex justify-between">
        <span>{Math.round(low)}–{Math.round(high)} ft elevation</span>
        <span>{(distance / 1000).toFixed(1)} km</span>
      </div>
      <canvas
        ref={canvas}
        width={width}
        height={height}
        role="img"
        aria-label={`Elevation profile from 0 to ${(distance / 1000).toFixed(1)} km, ${Math.round(low)} to ${Math.round(high)} ft`}
        className="my-1 h-24 w-full rounded border bg-muted/25"
      />
      <figcaption className="flex flex-wrap gap-x-3">
        <span><i className="mr-1 inline-block size-2 rounded-full bg-stone-500" />Surface</span>
        {hasFlightLine && <span><i className="mr-1 inline-block size-2 rounded-full bg-blue-600" />Flight</span>}
        {hasGaps && <span><i className="mr-1 inline-block size-2 rounded-full bg-amber-600" />Missing elevation</span>}
      </figcaption>
    </figure>
  );
}

function obstacleStatus(status: NonNullable<FlightRoute["obstacles"]>["status"]) {
  switch (status) {
    case "covered": return "Tall-structure catalog covers this route";
    case "partial": return "Tall-structure catalog covers part of this route";
    case "stale": return "Tall-structure catalog is stale";
    case "unavailable": return "Tall-structure coverage unavailable";
  }
}

export default function RouteProfile({ route }: { route: FlightRoute }) {
  const { terrain, obstacles, detourReasons } = route;
  if (!terrain && !obstacles && !detourReasons?.length) return null;
  const routeChecked = terrain?.status === "checked";
  return (
    <div className="mt-2 space-y-1 text-xs text-muted-foreground">
      {terrain && (
        <>
          {terrain.cruiseElevationFt !== undefined && <p>Cruise elevation · {Math.round(terrain.cruiseElevationFt)} ft (EGM2008)</p>}
          {terrain.heightAboveTakeoffFt !== undefined && <p>Height above takeoff · {Math.round(terrain.heightAboveTakeoffFt)} ft</p>}
          {terrain.tightestClearanceFt !== undefined && <p>Tightest modeled clearance · {Math.round(terrain.tightestClearanceFt)} ft</p>}
          {terrain.detail && terrain.detail !== route.detail && <p>{terrain.detail}</p>}
          {terrain.coverage === "gap" && terrain.status !== "coverage_gap" && <p>Elevation coverage gaps on the direct route.</p>}
          {terrain.samples?.length ? (
            <details open={routeChecked}>
              <summary className="cursor-pointer">Terrain profile · {terrain.source}</summary>
              <ElevationPlot samples={terrain.samples} />
            </details>
          ) : null}
        </>
      )}
      {obstacles && (
        <p>
          {obstacleStatus(obstacles.status)}
          {obstacles.effective && ` · effective ${obstacles.effective} · ${obstacles.source}`}
          {obstacles.freshUntil && ` · current through ${obstacles.freshUntil.slice(0, 10)} UTC (exclusive)`}
          {obstacles.effective && ` · reported structures from ${obstacles.minimumHeightMeters} m AGL`}
        </p>
      )}
      {detourReasons?.map((reason, index) => <p key={`${reason.kind}-${index}`}>{reason.name}</p>)}
    </div>
  );
}
