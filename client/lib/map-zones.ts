import * as mapboxgl from "mapbox-gl/esm";
import type { AirspaceZone, KeepOutZone } from "./chat-route";

type ZoneLayers = { source: string; fill: string; border: string };

export const routeZones = {
  source: "chat-keep-out-zones",
  fill: "chat-keep-out-fill",
  border: "chat-keep-out-border",
};
export const standaloneZones = {
  source: "chat-airspace-zones",
  fill: "chat-airspace-fill",
  border: "chat-airspace-border",
};

export function extendZoneBounds(bounds: mapboxgl.LngLatBounds, zones: KeepOutZone[]) {
  for (const { geometry } of zones) {
    const polygons = geometry.type === "Polygon" ? [geometry.coordinates] : geometry.coordinates;
    for (const polygon of polygons) {
      polygon[0]?.forEach(([lng, lat]) => bounds.extend([lng, lat]));
    }
  }
}

export function syncZoneLayers(
  map: mapboxgl.Map,
  layers: ZoneLayers,
  zones: (KeepOutZone | AirspaceZone)[],
  before?: string,
) {
  const data = {
    type: "FeatureCollection" as const,
    features: zones.map((zone) => ({
      type: "Feature" as const,
      geometry: zone.geometry,
      properties: {
        id: zone.id,
        name: zone.name,
        source: zone.source,
        attribution: zone.attribution ?? zone.source,
        kind: "kind" in zone ? zone.kind : "keep_out",
      },
    })),
  };
  const source = map.getSource<mapboxgl.GeoJSONSource>(layers.source);
  if (source) {
    source.setData(data);
    return;
  }
  map.addSource(layers.source, { type: "geojson", data });
  const color = [
    "case",
    ["==", ["get", "source"], "User avoid area"], "#7e22ce",
    ["==", ["get", "kind"], "keep_out"], "#b91c1c",
    "#0369a1",
  ] as const;
  map.addLayer({
    id: layers.fill, source: layers.source, type: "fill", slot: "top",
    paint: { "fill-color": [...color], "fill-opacity": 0.18 },
  }, before);
  map.addLayer({
    id: layers.border, source: layers.source, type: "line", slot: "top",
    paint: { "line-color": [...color], "line-width": 2, "line-dasharray": [2, 2] },
  }, before);
}

export function clearZoneLayers(map: mapboxgl.Map, { source, fill, border }: ZoneLayers) {
  if (map.getLayer(border)) map.removeLayer(border);
  if (map.getLayer(fill)) map.removeLayer(fill);
  if (map.getSource(source)) map.removeSource(source);
}

function zonesAtPoint(map: mapboxgl.Map, point: mapboxgl.Point) {
  const layers = [standaloneZones.fill, routeZones.fill].filter((id) => map.getLayer(id));
  return layers.length ? map.queryRenderedFeatures(point, { layers }) : [];
}

export function watchZoneLabels(map: mapboxgl.Map) {
  const popup = new mapboxgl.Popup({ closeButton: false, closeOnClick: false, offset: 10 });
  const canvas = map.getCanvas();
  let pinned = false;

  function showLabels(event: mapboxgl.MapMouseEvent, features: ReturnType<typeof zonesAtPoint>) {
    const entries = new Map<string, string>();
    for (const feature of features) {
      const { properties } = feature as { properties?: { id: string; name: string; attribution: string } };
      if (properties?.name) {
        entries.set(properties.id, [properties.name, properties.attribution].filter(Boolean).join(" · "));
      }
    }
    if (!entries.size) {
      popup.remove();
      return;
    }
    const content = document.createElement("ul");
    for (const label of entries.values()) {
      const item = document.createElement("li");
      item.textContent = label;
      content.append(item);
    }
    popup.setLngLat(event.lngLat).setDOMContent(content);
    if (!popup.isOpen()) popup.addTo(map);
  }

  function hover(event: mapboxgl.MapMouseEvent) {
    const features = zonesAtPoint(map, event.point);
    canvas.style.cursor = features.length ? "pointer" : "";
    if (!pinned) showLabels(event, features);
  }

  function leave() {
    canvas.style.cursor = "";
    if (!pinned) popup.remove();
  }

  function tap(event: mapboxgl.MapMouseEvent) {
    showLabels(event, zonesAtPoint(map, event.point));
    pinned = popup.isOpen();
  }

  map.on("mousemove", hover);
  map.on("mouseout", leave);
  map.on("click", tap);
  return () => {
    map.off("mousemove", hover);
    map.off("mouseout", leave);
    map.off("click", tap);
    canvas.style.cursor = "";
    popup.remove();
  };
}

export function isZoneClick(map: mapboxgl.Map, point: mapboxgl.Point) {
  return zonesAtPoint(map, point).length > 0;
}
