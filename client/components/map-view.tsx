"use client";

import { useEffect, useRef } from "react";
import * as mapboxgl from "mapbox-gl/esm";
import { mapPin, type AirspaceZone, type Coordinates, type FlightRoute, type MapPin, type RouteDetourReason, type RouteMap } from "@/lib/chat-route";

import { clearZoneLayers, extendZoneBounds, isZoneClick, routeZones, standaloneZones, syncZoneLayers, watchZoneLabels } from "@/lib/map-zones";

import { clearWeatherLayers, syncWeatherLayers, weatherDetails, weatherGeoJSON, type WeatherView } from "@/lib/map-weather";
import { animateWeather } from "@/lib/weather-animation";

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

type MapPins = Map<string, mapboxgl.Marker>;

type MapViewProps = {
  weatherView?: WeatherView;
  initialZoom: number;
  zoomRequest?: { level: number };
  onZoomChange: (level: number) => void;
  routeMap: RouteMap;
  zones: AirspaceZone[] | null;
  chatMapActive: boolean;
  animateRoute: boolean;
  onMapClick: (coordinates: Coordinates) => void;
};

function createPin(slotId: string, pin: MapPin) {
  const style = slotId === "start" || slotId === "destination" ? PIN_STYLES[slotId] : {
    label: pin.label ?? "Waypoint",
    color: pin.name === "AvoidChoice" ? "#7e22ce" : "#1d4ed8",
    labelSide: "left-full",
  };
  const marker = new mapboxgl.Marker({
    color: style.color,
    scale: 0.8,
    className: "pointer-events-none!",
  });
  const element = marker.getElement();
  element.setAttribute("aria-label", style.label);

  const caption = document.createElement("span");
  caption.textContent = style.label;
  caption.className = `absolute top-0 ${style.labelSide} rounded-md border border-neutral-200 bg-white px-2 py-1 text-xs font-semibold whitespace-nowrap text-neutral-900 shadow-sm`;
  element.append(caption);
  return marker;
}

function syncPins(map: mapboxgl.Map, markers: MapPins, route: RouteMap) {
  const pins: Record<string, MapPin | undefined> = { ...route.pins, start: route.start, destination: route.destination };
  for (const [slotId, marker] of markers) {
    if (!pins[slotId]) {
      marker.remove();
      markers.delete(slotId);
    }
  }
  for (const [slotId, pin] of Object.entries(pins)) {
    if (!pin) continue;
    const existing = markers.get(slotId);
    const position = existing?.getLngLat();
    if (position?.lng === pin.coordinates.lng && position.lat === pin.coordinates.lat) continue;
    const marker = existing ?? createPin(slotId, pin);
    marker.setLngLat(pin.coordinates);
    if (!existing) markers.set(slotId, marker.addTo(map));
  }
}

function previewLine(route: FlightRoute) {
  const coordinates = route.geometry?.coordinates;
  if (!coordinates || coordinates.length < 2) return;
  const line = [coordinates[0]];
  for (const [longitude, latitude] of coordinates.slice(1)) {
    const previous = line[line.length - 1][0];
    line.push([longitude + 360 * Math.round((previous - longitude) / 360), latitude]);
  }
  return { type: "LineString" as const, coordinates: line };
}

function routeBounds(route: FlightRoute): mapboxgl.LngLatBounds {
  const bounds = new mapboxgl.LngLatBounds();
  const line = previewLine(route);
  if (line) {
    line.coordinates.forEach(([lng, lat]) => bounds.extend([lng, lat]));
  } else {
    extendZoneBounds(bounds, route.keepOutZones ?? []);
  }
  route.detourReasons?.forEach(({ coordinates }) => bounds.extend(coordinates));
  return bounds;
}

export default function MapView({
  initialZoom,
  zoomRequest,
  onZoomChange,
  routeMap,
  zones,
  chatMapActive,
  animateRoute,
  onMapClick,
  weatherView,
}: MapViewProps) {
  const containerRef = useRef<HTMLDivElement>(null);
  const mapRef = useRef<mapboxgl.Map | null>(null);
  const styleReadyRef = useRef(false);
  const weatherPopup = useRef<mapboxgl.Popup | null>(null);
  const pinsRef = useRef<MapPins>(new Map());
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
    const dropPin = ({ point, lngLat }: mapboxgl.MapMouseEvent) => {
      const details = weatherDetails(map, point);
      if (details) {
        const content = document.createElement("div");
        content.className = "whitespace-pre-line text-xs";
        content.textContent = details;
        weatherPopup.current?.remove();
        weatherPopup.current = new mapboxgl.Popup().setLngLat(lngLat).setDOMContent(content).addTo(map);
      } else if (!isZoneClick(map, point)) {
        onMapClick({ lng: lngLat.lng, lat: lngLat.lat });
      }
    };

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
      pins.forEach((pin) => pin.remove());
      pins.clear();
      map.remove();
      mapRef.current = null;
      styleReadyRef.current = false;
    };
  }, [initialZoom, onMapClick, onZoomChange]);

  useEffect(() => {
    if (zoomRequest) mapRef.current?.setZoom(zoomRequest.level);
  }, [zoomRequest]);

  const { start, destination, pins, route } = routeMap;
  useEffect(() => {
    const map = mapRef.current;
    if (map) syncPins(map, pinsRef.current, { start, destination, pins });
  }, [start, destination, pins]);

  const focus = !route && routeMap.focus
    ? mapPin(routeMap, routeMap.focus)?.coordinates
    : undefined;
  const focusLng = focus?.lng;
  const focusLat = focus?.lat;

  useEffect(() => {
    const map = mapRef.current;
    if (!map) return;
    if (!route) {
      clearRoute(map);
      return;
    }
    return renderRoute(
      map,
      route.flightRoute,
      animateRoute,
      styleReadyRef.current,
    );
  }, [route, animateRoute]);

  const weather = route?.flightRoute.weather;
  useEffect(() => {
    const map = mapRef.current;
    if (!map) return;
    weatherPopup.current?.remove();
    if (!weather || !weatherView || (!weatherView.wind && !weatherView.precipitation)) {
      clearWeatherLayers(map);
      return;
    }
    const data = weatherGeoJSON(weather, weatherView);
    let stopAnimation: (() => void) | undefined;
    const sync = () => {
      syncWeatherLayers(map, data, weatherView, map.getLayer(ROUTE_SOURCE) ? ROUTE_SOURCE : undefined);
      stopAnimation?.();
      stopAnimation = animateWeather(map, data, weatherView);
    };
    map.on("style.load", sync);
    if (styleReadyRef.current) sync();
    return () => {
      map.off("style.load", sync);
      stopAnimation?.();
    };
  }, [weather, weatherView]);

  useEffect(() => {
    const map = mapRef.current;
    if (!map) return;
    if (route) {
      const bounds = routeBounds(route.flightRoute);
      if (!bounds.isEmpty()) map.fitBounds(bounds, { padding: 58, maxZoom: 15 });
    } else if (focusLng !== undefined && focusLat !== undefined) {
      map.flyTo({ center: [focusLng, focusLat], zoom: Math.max(map.getZoom(), 13) });
    }
    return () => {
      if (mapRef.current === map) map.stop();
    };
  }, [route, focusLng, focusLat]);

  useEffect(() => {
    const map = mapRef.current;
    if (!map || !zones) return;

    const sync = () => syncZoneLayers(
      map, standaloneZones, zones, map.getLayer(ROUTE_SOURCE) ? ROUTE_SOURCE : undefined,
    );
    map.on("style.load", sync);
    if (styleReadyRef.current) sync();

    const bounds = new mapboxgl.LngLatBounds();
    extendZoneBounds(bounds, zones);
    if (!bounds.isEmpty()) map.fitBounds(bounds, { padding: 58, maxZoom: 15, duration: 0 });

    return () => {
      map.off("style.load", sync);
      if (mapRef.current === map) clearZoneLayers(map, standaloneZones);
    };
  }, [zones]);

  useEffect(() => {
    const map = mapRef.current;
    if (map && (zones || route?.flightRoute.keepOutZones?.length)) return watchZoneLabels(map);
  }, [route, zones]);

  return <div ref={containerRef} className="size-full" aria-label="Map" />;
}

function clearRoute(map: mapboxgl.Map) {
  if (map.getLayer(ROUTE_SOURCE)) map.removeLayer(ROUTE_SOURCE);
  if (map.getSource(ROUTE_SOURCE)) map.removeSource(ROUTE_SOURCE);
  clearZoneLayers(map, routeZones);
}

function showDetourMarkers(map: mapboxgl.Map, reasons: RouteDetourReason[]) {
  return reasons.map(({ kind, name, coordinates }) => {
    const marker = document.createElement("button");
    marker.type = "button";
    marker.className = "size-4 rounded-full border-2 border-white bg-amber-600 shadow";
    marker.title = name;
    marker.setAttribute("aria-label", name);
    if (kind === "obstacle") marker.classList.replace("bg-amber-600", "bg-red-700");
    return new mapboxgl.Marker({ element: marker })
      .setLngLat(coordinates)
      .setPopup(new mapboxgl.Popup({ offset: 12 }).setText(name))
      .addTo(map);
  });
}

function renderRoute(
  map: mapboxgl.Map,
  route: FlightRoute,
  animate: boolean,
  styleReady: boolean,
) {
  const geometry = previewLine(route);
  const detourMarkers = showDetourMarkers(map, route.detourReasons ?? []);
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
    syncZoneLayers(
      map, routeZones, route.keepOutZones ?? [], map.getLayer(ROUTE_SOURCE) ? ROUTE_SOURCE : undefined,
    );
    if (!geometry) {
      if (map.getLayer(ROUTE_SOURCE)) map.removeLayer(ROUTE_SOURCE);
      if (map.getSource(ROUTE_SOURCE)) map.removeSource(ROUTE_SOURCE);
      return;
    }
    const data = { type: "Feature" as const, geometry, properties: {} };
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
    detourMarkers.forEach((marker) => marker.remove());
  };
}
