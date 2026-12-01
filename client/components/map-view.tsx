"use client";

import { useEffect, useRef, useState } from "react";
import * as mapboxgl from "mapbox-gl/esm";
import { Button } from "@/components/ui/button";

const LAGOS_CENTER: [number, number] = [3.3792, 6.5244];

const PIN_STYLES = {
  start: { label: "Start", color: "#047857", labelSide: "right-full" },
  destination: {
    label: "Destination",
    color: "#b91c1c",
    labelSide: "left-full",
  },
};

type MapPins = Partial<Record<keyof typeof PIN_STYLES, mapboxgl.Marker>>;

type MapViewProps = {
  level: number;
  onLevelChange: (level: number) => void;
};

function createPin(kind: keyof MapPins) {
  const { label, color, labelSide } = PIN_STYLES[kind];
  const marker = new mapboxgl.Marker({
    color,
    scale: 0.8,
    className: "pointer-events-none!",
  });
  const element = marker.getElement();
  element.setAttribute("aria-label", label);

  const caption = document.createElement("span");
  caption.textContent = label;
  caption.className = `absolute top-0 ${labelSide} rounded-md border border-neutral-200 bg-white px-2 py-1 text-xs font-semibold whitespace-nowrap text-neutral-900 shadow-sm`;
  element.append(caption);
  return marker;
}

function removePins(pins: MapPins) {
  pins.start?.remove();
  pins.destination?.remove();
  delete pins.start;
  delete pins.destination;
}

export default function MapView({ level, onLevelChange }: MapViewProps) {
  const containerRef = useRef<HTMLDivElement>(null);
  const mapRef = useRef<mapboxgl.Map | null>(null);
  const pinsRef = useRef<MapPins>({});
  const [hasPins, setHasPins] = useState(false);
  const initialLevelRef = useRef(level);
  const onLevelChangeRef = useRef(onLevelChange);

  useEffect(() => {
    onLevelChangeRef.current = onLevelChange;
  }, [onLevelChange]);

  useEffect(() => {
    const container = containerRef.current;
    const accessToken = process.env.NEXT_PUBLIC_MAPBOX_ACCESS_TOKEN;

    if (!container || !accessToken) return;

    const map = new mapboxgl.Map({
      accessToken,
      container,
      style: "mapbox://styles/mapbox/standard",
      center: LAGOS_CENTER,
      zoom: initialLevelRef.current,
    });
    mapRef.current = map;

    const resizeObserver = new ResizeObserver(() => map.resize());
    resizeObserver.observe(container);

    let disposed = false;
    const syncLevel = () =>
      onLevelChangeRef.current(Number(map.getZoom().toFixed(1)));
    const pins = pinsRef.current;
    const dropPin = ({ lngLat }: mapboxgl.MapMouseEvent) => {
      const kind = pins.start ? "destination" : "start";
      const pin = pins[kind];

      if (pin) {
        pin.setLngLat(lngLat);
      } else {
        pins[kind] = createPin(kind).setLngLat(lngLat).addTo(map);
      }

      if (kind === "start") setHasPins(true);
      console.log(PIN_STYLES[kind].label, {
        latitude: lngLat.lat,
        longitude: lngLat.lng,
      });
    };

    map.on("zoom", syncLevel);
    map.on("click", dropPin);

    if ("geolocation" in navigator) {
      navigator.geolocation.getCurrentPosition(
        ({ coords }) => {
          if (!disposed) map.setCenter([coords.longitude, coords.latitude]);
        },
        () => {
          // Keep the map centered on Lagos when location is unavailable.
        },
      );
    }

    return () => {
      disposed = true;
      resizeObserver.disconnect();
      map.off("zoom", syncLevel);
      map.off("click", dropPin);
      removePins(pins);
      map.remove();
      mapRef.current = null;
    };
  }, []);

  useEffect(() => {
    const map = mapRef.current;
    if (map && Math.abs(map.getZoom() - level) > 0.05) map.setZoom(level);
  }, [level]);

  function clearPins() {
    removePins(pinsRef.current);
    setHasPins(false);
  }

  return (
    <>
      <div ref={containerRef} className="size-full" aria-label="Map" />
      {hasPins && (
        <Button
          className="absolute top-4 right-4 z-10 min-h-11 rounded-xl shadow-lg"
          type="button"
          variant="outline"
          onClick={clearPins}
        >
          Clear pins
        </Button>
      )}
    </>
  );
}
