import { useId, useState } from "react";
import { ChevronDown, ChevronUp, SlidersVertical, Trash2 } from "lucide-react";
import RouteWeatherControls from "@/components/route-weather-controls";
import type { WeatherView } from "@/lib/map-weather";
import { Button } from "@/components/ui/button";
import { Slider } from "@/components/ui/slider";
import type { MapItem, RouteMap } from "@/lib/chat-route";

const MIN_ZOOM = 1;
const MAX_ZOOM = 22;
const MAP_ITEMS = [
  { id: "start", label: "Start pin" },
  { id: "destination", label: "Destination pin" },
  { id: "route", label: "Flight route" },
] as const;

type MapControlsProps = {
  zoom: number;
  onZoomChange: (zoom: number) => void;
  routeMap: RouteMap;
  onDeleteItem: (item: MapItem) => void;
  zonesVisible: boolean;
  onRemoveZones: () => void;
  weatherView?: WeatherView;
  onWeatherChange: (view: WeatherView) => void;
};

export default function MapControls({
  zoom, onZoomChange, routeMap, onDeleteItem, zonesVisible, onRemoveZones, weatherView, onWeatherChange,
}: MapControlsProps) {
  const [expanded, setExpanded] = useState(true);
  const contentId = useId();
  const items = MAP_ITEMS.filter(({ id }) => routeMap[id]);
  const weather = routeMap.route?.flightRoute.weather;

  return (
    <section
      className="absolute bottom-8 left-4 z-10 flex w-max min-w-28 max-w-[calc(100%_-_2rem)] flex-col gap-1 rounded-2xl border border-white/60 bg-white/75 p-2.5 text-neutral-900 shadow-lg backdrop-blur-md"
      aria-label="Map controls"
    >
      <button
        className="flex w-full items-center justify-between gap-1 rounded-md px-1 py-0.5 text-xs font-semibold"
        type="button"
        aria-expanded={expanded}
        aria-controls={contentId}
        onClick={() => setExpanded(!expanded)}
      >
        <SlidersVertical className="size-4 mr-2" />
        Controls
        {expanded ? (
          <ChevronDown aria-hidden="true" className="size-4" />
        ) : (
          <ChevronUp aria-hidden="true" className="size-4" />
        )}
      </button>
      <div
        id={contentId}
        className={expanded ? "flex gap-3 overflow-x-auto p-1" : "hidden"}
      >
        <div className="grid min-w-16 shrink-0 justify-items-center gap-2">
          <span className="whitespace-nowrap text-xs font-semibold tabular-nums">
            Zoom {zoom.toFixed(1)}
          </span>
          <button
            className="grid size-8 place-items-center rounded-lg border border-neutral-300 bg-white/90 text-xl leading-none text-neutral-900 enabled:cursor-pointer disabled:cursor-not-allowed disabled:opacity-45"
            type="button"
            aria-label="Zoom in"
            disabled={zoom >= MAX_ZOOM}
            onClick={() => onZoomChange(Math.min(MAX_ZOOM, zoom + 1))}
          >
            +
          </button>
          <Slider
            className="h-40 w-5"
            label="Zoom level"
            min={MIN_ZOOM}
            max={MAX_ZOOM}
            step={0.1}
            value={zoom}
            onValueChange={onZoomChange}
            orientation="vertical"
          />
          <button
            className="grid size-8 place-items-center rounded-lg border border-neutral-300 bg-white/90 text-xl leading-none text-neutral-900 enabled:cursor-pointer disabled:cursor-not-allowed disabled:opacity-45"
            type="button"
            aria-label="Zoom out"
            disabled={zoom <= MIN_ZOOM}
            onClick={() => onZoomChange(Math.max(MIN_ZOOM, zoom - 1))}
          >
            −
          </button>
        </div>
        {(items.length > 0 || zonesVisible) && (
          <section aria-label="Map objects" className="grid w-44 min-w-28 grid-cols-1 gap-1.5 self-start border-l border-neutral-300 pl-2">
            <h2 className="text-xs font-semibold">Map objects</h2>
            <ul aria-label="Map items" className="grid gap-1">
              {items.map(({ id, label }) => {
                const detail = id === "route"
                  ? routeMap.route?.flightRoute.label
                  : routeMap[id]?.locationName;
                return (
                  <li key={id} className="flex min-w-0 items-start justify-between gap-1">
                    <span className="min-w-0 flex-1 wrap-anywhere">
                      <span className="block text-xs font-semibold">{label}</span>
                      {detail && (
                        <span title={detail} className="block text-xs text-neutral-600">
                          {detail}
                        </span>
                      )}
                    </span>
                    <Button
                      type="button"
                      variant="ghost"
                      size="icon-sm"
                      className="shrink-0 hover:bg-red-100 hover:text-red-700"
                      aria-label={`Delete ${label.toLowerCase()}`}
                      onClick={() => onDeleteItem(id)}
                    >
                      <Trash2 aria-hidden="true" />
                    </Button>
                  </li>
                );
              })}
              {zonesVisible && (
                <li>
                  <Button type="button" variant="ghost" size="sm" className="h-auto min-h-7 max-w-full whitespace-normal" onClick={onRemoveZones}>
                    <Trash2 aria-hidden="true" />
                    Remove zones
                  </Button>
                </li>
              )}
            </ul>
          </section>
        )}
        {weather && weatherView && (
          <RouteWeatherControls weather={weather} view={weatherView} onChange={onWeatherChange} />
        )}
      </div>
    </section>
  );
}
