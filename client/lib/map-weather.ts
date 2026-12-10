import type * as mapboxgl from "mapbox-gl/esm";
import type { RouteWeather } from "@/lib/chat-route";

export type WeatherView = { hour: string; wind: boolean; precipitation: boolean };

const SOURCE = "chat-route-weather";
const WIND_FILL = "route-weather-wind";
const RAIN_FILL = "route-weather-precipitation";
const OUTLINE = "route-weather-outline";
const ARROWS = "route-weather-arrows";
const MARKERS = "route-weather-markers";
const MARKER_LABELS = "route-weather-marker-labels";

export function weatherHours(weather: RouteWeather) {
  return Array.from(new Set(weather.cells?.flatMap((cell) => cell.hours.map(({ hour }) => hour)))).sort();
}

function windVector(wind: { speedMps: number; fromDeg: number }) {
  const angle = wind.fromDeg * Math.PI / 180;
  return [wind.speedMps * Math.sin(angle), wind.speedMps * Math.cos(angle)] as const;
}

function windAtHeight(sample: NonNullable<RouteWeather["cells"]>[number]["hours"][number], height: number) {
  const [a, b, fraction] = height <= 80
    ? [sample.wind10m, sample.wind80m, (height - 10) / 70] as const
    : [sample.wind80m, sample.wind120m, (height - 80) / 40] as const;
  const [ae, an] = windVector(a);
  const [be, bn] = windVector(b);
  const east = ae + (be - ae) * fraction;
  const north = an + (bn - an) * fraction;
  return {
    speedMps: Math.hypot(east, north),
    towardDeg: (Math.atan2(east, north) * 180 / Math.PI + 540) % 360,
  };
}

export function weatherGeoJSON(weather: RouteWeather, view: WeatherView) {
  const features: {
    type: "Feature";
    properties: { speedMps: number; towardDeg: number; marker: string; exceeded: boolean; precipitation: number; details: string };
    geometry: { type: "Polygon"; coordinates: number[][][] } | { type: "Point"; coordinates: number[] };
  }[] = [];
  for (const cell of weather.cells ?? []) {
    const sample = cell.hours.find(({ hour }) => Date.parse(hour) === Date.parse(view.hour));
    if (!sample) continue;
    const [west, south, east, north] = cell.bounds;
    const wind = windAtHeight(sample, weather.windHeightMeters);
    const exceeded = Math.max(sample.gust10mMps, sample.wind10m.speedMps, sample.wind80m.speedMps,
      sample.wind120m.speedMps) > weather.maxWindSpeedMps;
    const thunder = [95, 96, 99].includes(sample.weatherCode);
    const marker = [view.wind && exceeded ? "Wind limit" : "", view.precipitation && thunder ? "Thunderstorm" : ""]
      .filter(Boolean).join(" · ");
    const properties = {
      ...wind, marker, exceeded: view.wind && exceeded,
      precipitation: sample.precipitationMm,
      details: [
        ...[10, 80, 120].map((h) => {
          const value = h === 10 ? sample.wind10m : h === 80 ? sample.wind80m : sample.wind120m;
          return `${h} m wind ${value.speedMps} m/s from ${value.fromDeg}°`;
        }),
        `10 m gust ${sample.gust10mMps} m/s`,
        `Precipitation ${sample.precipitationMm} mm`,
        `WMO code ${sample.weatherCode}`,
        `Forecast grid center ${cell.gridCenter.lat.toFixed(3)}°, ${cell.gridCenter.lng.toFixed(3)}°`,
      ].join("\n"),
    };
    features.push({
      type: "Feature", properties,
      geometry: { type: "Polygon", coordinates: [[[west, south], [east, south], [east, north], [west, north], [west, south]]] },
    }, {
      type: "Feature", properties,
      geometry: { type: "Point", coordinates: [(west + east) / 2, (south + north) / 2] },
    });
  }
  return { type: "FeatureCollection" as const, features };
}

export function syncWeatherLayers(map: mapboxgl.Map, data: ReturnType<typeof weatherGeoJSON>, view: WeatherView, before?: string) {
  const source = map.getSource<mapboxgl.GeoJSONSource>(SOURCE);
  if (source) source.setData(data);
  else map.addSource(SOURCE, { type: "geojson", data });

  if (!map.getLayer(OUTLINE)) {
    const polygon = ["==", "$type", "Polygon"] as const;
    const point = ["==", "$type", "Point"] as const;
    map.addLayer({
      id: WIND_FILL, slot: "top", type: "fill", source: SOURCE, filter: [...polygon],
      paint: {
        "fill-color": ["step", ["get", "speedMps"], "#bae6fd", 5, "#38bdf8", 10, "#0369a1", 15, "#172554"],
        "fill-opacity": 0.18,
      },
    }, before);
    map.addLayer({
      id: RAIN_FILL, slot: "top", type: "fill", source: SOURCE, filter: [...polygon],
      paint: {
        "fill-color": ["interpolate", ["linear"], ["get", "precipitation"], 0, "#7dd3fc", 1, "#38bdf8", 5, "#2563eb", 10, "#4338ca"],
        "fill-opacity": ["interpolate", ["linear"], ["get", "precipitation"], 0, 0, 0.1, 0.19, 5, 0.33, 10, 0.44],
      },
    }, before);
    map.addLayer({
      id: OUTLINE, slot: "top", type: "line", source: SOURCE, filter: [...polygon],
      paint: { "line-color": "#334155", "line-opacity": 0.35, "line-width": 1, "line-dasharray": [2, 2] },
    }, before);
    const textPaint: mapboxgl.SymbolLayerSpecification["paint"] = {
      "text-color": "#0f172a", "text-halo-color": "#fff", "text-halo-width": 1.5,
    };
    map.addLayer({
      id: ARROWS, slot: "top", type: "symbol", source: SOURCE,
      filter: ["all", [...point], [">", ["get", "speedMps"], 0.01]],
      layout: {
        "text-field": "↑", "text-size": 20, "text-rotate": ["get", "towardDeg"],
        "text-rotation-alignment": "map", "text-allow-overlap": true,
      },
      paint: textPaint,
    });
    const markerFilter: mapboxgl.CircleLayerSpecification["filter"] = ["all", [...point], ["!=", ["get", "marker"], ""]];
    map.addLayer({
      id: MARKERS, slot: "top", type: "circle", source: SOURCE, filter: markerFilter,
      paint: {
        "circle-radius": 13, "circle-color": ["case", ["get", "exceeded"], "#ef4444", "#a855f7"],
        "circle-opacity": 0.55, "circle-stroke-color": "#fff", "circle-stroke-width": 1,
      },
    }, ARROWS);
    map.addLayer({
      id: MARKER_LABELS, slot: "top", type: "symbol", source: SOURCE, filter: markerFilter,
      layout: { "text-field": ["get", "marker"], "text-size": 12, "text-anchor": "top", "text-offset": [0, 1.15] },
      paint: textPaint,
    });
  }

  for (const [layer, visible] of [[WIND_FILL, view.wind], [ARROWS, view.wind], [RAIN_FILL, view.precipitation]] as const) {
    map.setLayoutProperty(layer, "visibility", visible ? "visible" : "none");
  }
}

export function weatherDetails(map: mapboxgl.Map, point: mapboxgl.Point): string | undefined {
  if (!map.getLayer(OUTLINE)) return;
  const layers = [WIND_FILL, RAIN_FILL].filter((id) => map.getLayoutProperty(id, "visibility") === "visible");
  const feature = map.queryRenderedFeatures(point, { layers })[0] as { properties?: { details?: string } } | undefined;
  return feature?.properties?.details;
}

export function clearWeatherLayers(map: mapboxgl.Map) {
  for (const layer of [MARKER_LABELS, MARKERS, ARROWS, OUTLINE, RAIN_FILL, WIND_FILL]) {
    if (map.getLayer(layer)) map.removeLayer(layer);
  }
  if (map.getSource(SOURCE)) map.removeSource(SOURCE);
}
