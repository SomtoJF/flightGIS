"use client";

import { useEffect, useRef } from "react";
import * as mapboxgl from "mapbox-gl/esm";
import type { Coordinates, FlightRoute, RouteMap } from "@/lib/chat-route";

const ROUTE_SOURCE = "chat-flight-route";
const PLAYBACK_DURATION = 1200;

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
  initialZoom: number;
  zoomRequest?: { level: number };
  onZoomChange: (level: number) => void;
  routeMap: RouteMap;
  chatMapActive: boolean;
  animateRoute: boolean;
  onMapClick: (coordinates: Coordinates) => void;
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

function updatePin(
  map: mapboxgl.Map,
  pins: MapPins,
  role: keyof MapPins,
  coordinates?: Coordinates,
) {
  const existing = pins[role];
  if (!coordinates) {
    existing?.remove();
    delete pins[role];
    return;
  }
  const pin = existing ?? createPin(role);
  pin.setLngLat(coordinates);
  if (!existing) pins[role] = pin.addTo(map);
}

function previewLine(route: FlightRoute): FlightRoute["geometry"] {
  const [start, end] = route.geometry.coordinates;
  const delta = end[0] - start[0];
  const lng = delta > 180 ? end[0] - 360 : delta < -180 ? end[0] + 360 : end[0];
  return { type: "LineString", coordinates: [start, [lng, end[1]]] };
}

export default function MapView({
  initialZoom,
  zoomRequest,
  onZoomChange,
  routeMap,
  chatMapActive,
  animateRoute,
  onMapClick,
}: MapViewProps) {
  const containerRef = useRef<HTMLDivElement>(null);
  const mapRef = useRef<mapboxgl.Map | null>(null);
  const styleReadyRef = useRef(false);
  const pinsRef = useRef<MapPins>({});
  const chatMapActiveRef = useRef(chatMapActive);

  useEffect(() => {
    chatMapActiveRef.current = chatMapActive;
  }, [chatMapActive]);

  useEffect(() => {
    const container = containerRef.current;
    const accessToken = process.env.NEXT_PUBLIC_MAPBOX_ACCESS_TOKEN;

    if (!container || !accessToken) return;

    const map = new mapboxgl.Map({
      accessToken,
      container,
      style: "mapbox://styles/mapbox/standard",
      center: LAGOS_CENTER,
      zoom: initialZoom,
    });
    mapRef.current = map;

    const resizeObserver = new ResizeObserver(() => map.resize());
    resizeObserver.observe(container);

    let disposed = false;
    const syncLevel = () => onZoomChange(Number(map.getZoom().toFixed(1)));
    const pins = pinsRef.current;
    const dropPin = ({ lngLat: { lng, lat } }: mapboxgl.MapMouseEvent) =>
      onMapClick({ lng, lat });

    map.on("zoom", syncLevel);
    map.on("click", dropPin);
    map.once("style.load", () => {
      styleReadyRef.current = true;
    });

    if ("geolocation" in navigator) {
      navigator.geolocation.getCurrentPosition(
        ({ coords }) => {
          if (!disposed && !chatMapActiveRef.current)
            map.setCenter([coords.longitude, coords.latitude]);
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
      styleReadyRef.current = false;
    };
  }, [initialZoom, onMapClick, onZoomChange]);

  useEffect(() => {
    if (zoomRequest) mapRef.current?.setZoom(zoomRequest.level);
  }, [zoomRequest]);

  const start = routeMap.start?.coordinates;
  const destination = routeMap.destination?.coordinates;
  useEffect(() => {
    const map = mapRef.current;
    if (!map) return;
    updatePin(map, pinsRef.current, "start", start);
    updatePin(map, pinsRef.current, "destination", destination);
  }, [start, destination]);

  const route = routeMap.route;
  const focus =
    !route && routeMap.focus
      ? routeMap[routeMap.focus]?.coordinates
      : undefined;

  useEffect(() => {
    const map = mapRef.current;
    if (!map) return;
    if (!route) {
      if (map.getLayer(ROUTE_SOURCE)) map.removeLayer(ROUTE_SOURCE);
      if (map.getSource(ROUTE_SOURCE)) map.removeSource(ROUTE_SOURCE);
      return;
    }
    return renderRoute(
      map,
      route.flightRoute,
      animateRoute,
      styleReadyRef.current,
    );
  }, [route, animateRoute]);

  useEffect(() => {
    const map = mapRef.current;
    if (!map || (!route && !focus)) return;
    if (route) {
      map.fitBounds(previewLine(route.flightRoute).coordinates, {
        padding: 58,
        maxZoom: 15,
      });
    } else if (focus) {
      map.flyTo({ center: focus, zoom: Math.max(map.getZoom(), 13) });
    }
    return () => {
      if (mapRef.current === map) map.stop();
    };
  }, [route, focus]);

  return <div ref={containerRef} className="size-full" aria-label="Map" />;
}

function renderRoute(
  map: mapboxgl.Map,
  route: FlightRoute,
  animate: boolean,
  styleReady: boolean,
) {
  const data = {
    type: "Feature" as const,
    geometry: previewLine(route),
    properties: {},
  };
  const reduceMotion = window.matchMedia("(prefers-reduced-motion: reduce)");
  let frame = 0;
  let progress = animate && !reduceMotion.matches ? 0 : 1;
  let startedAt: number | undefined;

  function trimOffset(): [number, number] {
    return progress < 1 ? [progress, 1] : [0, 0];
  }

  function drawFrame(now: number) {
    if (!map.getLayer(ROUTE_SOURCE)) return;
    startedAt ??= now;
    progress = reduceMotion.matches
      ? 1
      : Math.min((now - startedAt) / PLAYBACK_DURATION, 1);
    map.setPaintProperty(ROUTE_SOURCE, "line-trim-offset", trimOffset());
    if (progress < 1) frame = requestAnimationFrame(drawFrame);
  }

  function syncRoute() {
    const source = map.getSource<mapboxgl.GeoJSONSource>(ROUTE_SOURCE);
    if (source) {
      source.setData(data);
    } else {
      map.addSource(ROUTE_SOURCE, { type: "geojson", data, lineMetrics: true });
    }
    if (map.getLayer(ROUTE_SOURCE)) {
      map.setPaintProperty(ROUTE_SOURCE, "line-trim-offset", trimOffset());
    } else {
      map.addLayer({
        id: ROUTE_SOURCE,
        source: ROUTE_SOURCE,
        type: "line",
        slot: "top",
        layout: { "line-cap": "round" },
        paint: {
          "line-color": "#2563eb",
          "line-width": 5,
          "line-trim-offset": trimOffset(),
        },
      });
    }
    cancelAnimationFrame(frame);
    if (progress < 1) frame = requestAnimationFrame(drawFrame);
  }

  map.on("style.load", syncRoute);
  if (styleReady) syncRoute();
  return () => {
    cancelAnimationFrame(frame);
    map.off("style.load", syncRoute);
  };
}
