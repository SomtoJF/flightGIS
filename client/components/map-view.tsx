"use client";

import { useEffect, useRef, useState } from "react";
import * as mapboxgl from "mapbox-gl/esm";
import { Button } from "@/components/ui/button";
import type { FlightRoute, LocationChoice, RouteMap } from "@/lib/chat-route";

const ROUTE_SOURCE = "chat-flight-route";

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
  routeMap: RouteMap | null;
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

function updatePin(map: mapboxgl.Map, pins: MapPins, role: keyof MapPins, location?: LocationChoice) {
  const existing = pins[role];
  if (!location) {
    existing?.remove();
    delete pins[role];
    return;
  }
  const pin = existing ?? createPin(role);
  pin.setLngLat(location.coordinates);
  if (!existing) pins[role] = pin.addTo(map);
}

function previewLine(route: FlightRoute): FlightRoute["geometry"] {
  const [start, end] = route.geometry.coordinates;
  const delta = end[0] - start[0];
  const lng = delta > 180 ? end[0] - 360 : delta < -180 ? end[0] + 360 : end[0];
  return { type: "LineString", coordinates: [start, [lng, end[1]]] };
}

export default function MapView({ level, onLevelChange, routeMap }: MapViewProps) {
  const containerRef = useRef<HTMLDivElement>(null);
  const mapRef = useRef<mapboxgl.Map | null>(null);
  const pinsRef = useRef<MapPins>({});
  const chatPinsRef = useRef<MapPins>({});
  const chatMapActive = useRef(false);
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
    const chatPins = chatPinsRef.current;
    const dropPin = ({ lngLat }: mapboxgl.MapMouseEvent) => {
      if (chatMapActive.current) return;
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
          if (!disposed && !chatMapActive.current) map.setCenter([coords.longitude, coords.latitude]);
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
      removePins(chatPins);
      map.remove();
      mapRef.current = null;
    };
  }, []);

  useEffect(() => {
    const map = mapRef.current;
    if (map && Math.abs(map.getZoom() - level) > 0.05) map.setZoom(level);
  }, [level]);

  useEffect(() => {
    const map = mapRef.current;
    if (!map) return;
    chatMapActive.current = routeMap !== null;
    for (const pin of Object.values(pinsRef.current)) {
      pin.getElement().hidden = chatMapActive.current;
    }
    updatePin(map, chatPinsRef.current, "start", routeMap?.start);
    updatePin(map, chatPinsRef.current, "destination", routeMap?.destination);
  }, [routeMap]);

  const route = routeMap?.route;
  const focus = routeMap?.focus ?? routeMap?.start?.coordinates ?? routeMap?.destination?.coordinates;

  useEffect(() => {
    const map = mapRef.current;
    if (!map) return;
    function syncRoute() {
      if (!map) return;
      const line = route ? previewLine(route) : null;
      const data = line
        ? { type: "Feature" as const, geometry: line, properties: {} }
        : { type: "FeatureCollection" as const, features: [] };
      const source = map.getSource<mapboxgl.GeoJSONSource>(ROUTE_SOURCE);
      if (source) {
        source.setData(data);
      } else if (line) {
        map.addSource(ROUTE_SOURCE, { type: "geojson", data });
        map.addLayer({
          id: ROUTE_SOURCE,
          source: ROUTE_SOURCE,
          type: "line",
          slot: "top",
          layout: { "line-cap": "round" },
          paint: { "line-color": "#2563eb", "line-width": 5 },
        });
      }
    }
    function installWhenIdle() {
      if (!map?.getSource(ROUTE_SOURCE)) syncRoute();
    }
    map.on("style.load", syncRoute);
    if (map.getSource(ROUTE_SOURCE) || map.isStyleLoaded()) {
      syncRoute();
    } else if (route) {
      // A loaded style can still report false while its initial sources load.
      map.once("idle", installWhenIdle);
    }
    return () => {
      map.off("style.load", syncRoute);
      map.off("idle", installWhenIdle);
    };
  }, [route]);

  useEffect(() => {
    const map = mapRef.current;
    if (!map) return;
    if (route) {
      map.fitBounds(previewLine(route).coordinates, { padding: 58, maxZoom: 15 });
    } else if (focus) {
      map.flyTo({ center: focus, zoom: Math.max(map.getZoom(), 13) });
    }
  }, [route, focus]);

  function clearPins() {
    removePins(pinsRef.current);
    setHasPins(false);
  }

  return (
    <>
      <div ref={containerRef} className="size-full" aria-label="Map" />
      {hasPins && !routeMap && (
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
