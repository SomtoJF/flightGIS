"use client";

import { useEffect, useRef } from "react";
import * as mapboxgl from "mapbox-gl/esm";

const LAGOS_CENTER: [number, number] = [3.3792, 6.5244];

type MapViewProps = {
  level: number;
  onLevelChange: (level: number) => void;
};

export default function MapView({ level, onLevelChange }: MapViewProps) {
  const containerRef = useRef<HTMLDivElement>(null);
  const mapRef = useRef<mapboxgl.Map | null>(null);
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
    map.on("zoom", syncLevel);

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
      map.remove();
      mapRef.current = null;
    };
  }, []);

  useEffect(() => {
    const map = mapRef.current;
    if (map && Math.abs(map.getZoom() - level) > 0.05) map.setZoom(level);
  }, [level]);

  return <div ref={containerRef} className="size-full" aria-label="Map" />;
}
