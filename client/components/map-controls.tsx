import { useId, useState } from "react";
import { ChevronDown, ChevronUp, SlidersVertical } from "lucide-react";
import { Slider } from "@/components/ui/slider";

const MIN_ZOOM = 1;
const MAX_ZOOM = 22;

type MapControlsProps = {
  zoom: number;
  onZoomChange: (zoom: number) => void;
};

export default function MapControls({ zoom, onZoomChange }: MapControlsProps) {
  const [expanded, setExpanded] = useState(true);
  const contentId = useId();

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
      </div>
    </section>
  );
}
