import type * as mapboxgl from "mapbox-gl/esm";
import type { WeatherView, weatherGeoJSON } from "@/lib/map-weather";

type WeatherData = ReturnType<typeof weatherGeoJSON>;
type XY = { x: number; y: number };

const MAX_PARTICLES_PER_CELL = 360;
const PARTICLE_ORIGINS = Array.from({ length: MAX_PARTICLES_PER_CELL },
  () => ({ x: Math.random(), y: Math.random() }));

function projectCell(map: mapboxgl.Map, ring: number[][], towardDeg: number, width: number, height: number) {
  const [[west, south], , [east, north]] = ring;
  const lng = (west + east) / 2;
  const lat = (south + north) / 2;
  const shift = 360 * Math.round((map.getCenter().lng - lng) / 360);
  const corners = ring.slice(0, -1).map(([x, y]) => map.project([x + shift, y]));
  const left = Math.max(0, Math.min(...corners.map(({ x }) => x)));
  const top = Math.max(0, Math.min(...corners.map(({ y }) => y)));
  const right = Math.min(width, Math.max(...corners.map(({ x }) => x)));
  const bottom = Math.min(height, Math.max(...corners.map(({ y }) => y)));
  if (right - left < 3 || bottom - top < 3) return;

  const angle = towardDeg * Math.PI / 180;
  const center = map.project([lng + shift, lat]);
  const ahead = map.project([
    lng + shift + 0.01 * Math.sin(angle) / Math.max(0.1, Math.cos(lat * Math.PI / 180)),
    lat + 0.01 * Math.cos(angle),
  ]);
  const length = Math.hypot(ahead.x - center.x, ahead.y - center.y) || 1;
  const clip = new Path2D();
  clip.moveTo(corners[0].x, corners[0].y);
  for (const corner of corners.slice(1)) clip.lineTo(corner.x, corner.y);
  clip.closePath();
  return {
    clip, left, top, width: right - left, height: bottom - top,
    wind: { x: (ahead.x - center.x) / length, y: (ahead.y - center.y) / length },
  };
}

type ProjectedCell = NonNullable<ReturnType<typeof projectCell>>;

function wrap(value: number, range: number) {
  return ((value % range) + range) % range;
}

function strokeParticles(
  context: CanvasRenderingContext2D,
  cell: ProjectedCell,
  flow: { velocity: XY; length: number; density: number; color: string; shadow: string },
  time: number,
) {
  const count = Math.min(MAX_PARTICLES_PER_CELL, Math.ceil(cell.width * cell.height * flow.density));
  const speed = Math.hypot(flow.velocity.x, flow.velocity.y);
  const tailX = flow.velocity.x / speed * flow.length;
  const tailY = flow.velocity.y / speed * flow.length;
  const padding = flow.length;
  context.beginPath();
  for (let i = 0; i < count; i++) {
    const origin = PARTICLE_ORIGINS[i];
    const x = cell.left - padding + wrap(origin.x * (cell.width + 2 * padding) + time * flow.velocity.x, cell.width + 2 * padding);
    const y = cell.top - padding + wrap(origin.y * (cell.height + 2 * padding) + time * flow.velocity.y, cell.height + 2 * padding);
    context.moveTo(x - tailX, y - tailY);
    context.lineTo(x, y);
  }
  context.lineWidth = 2.6;
  context.strokeStyle = flow.shadow;
  context.stroke();
  context.lineWidth = 1.1;
  context.strokeStyle = flow.color;
  context.stroke();
}

export function animateWeather(map: mapboxgl.Map, data: WeatherData, view: WeatherView) {
  const fields = data.features.flatMap(({ geometry, properties }) => {
    if (geometry.type !== "Polygon") return [];
    const wind = view.wind ? properties.speedMps : 0;
    const rain = view.precipitation ? properties.precipitation : 0;
    return wind > 0.01 || rain > 0
      ? [{ ring: geometry.coordinates[0], wind, rain, towardDeg: properties.towardDeg }]
      : [];
  });
  if (!fields.length) return;

  const canvas = document.createElement("canvas");
  const context = canvas.getContext("2d");
  if (!context) return;
  canvas.className = "pointer-events-none absolute inset-0 size-full";
  canvas.setAttribute("aria-hidden", "true");
  canvas.dataset.weatherAnimation = "";
  map.getCanvasContainer().append(canvas);

  const reducedMotion = window.matchMedia("(prefers-reduced-motion: reduce)");
  let projected: { cell: ProjectedCell; wind: number; rain: number }[] = [];
  let frame = 0;
  let lastDraw = -Infinity;
  let cameraChanged = true;
  let width = 0;
  let height = 0;

  const syncCamera = () => {
    width = canvas.clientWidth;
    height = canvas.clientHeight;
    const scale = Math.min(window.devicePixelRatio, 2);
    const pixelWidth = Math.round(width * scale);
    const pixelHeight = Math.round(height * scale);
    if (canvas.width !== pixelWidth || canvas.height !== pixelHeight) {
      canvas.width = pixelWidth;
      canvas.height = pixelHeight;
    }
    context.setTransform(scale, 0, 0, scale, 0, 0);
    projected = fields.flatMap(({ ring, wind, rain, towardDeg }) => {
      const cell = projectCell(map, ring, towardDeg, width, height);
      return cell ? [{ cell, wind, rain }] : [];
    });
    cameraChanged = false;
  };

  const draw = (now: number) => {
    frame = requestAnimationFrame(draw);
    if (!cameraChanged && now - lastDraw < 1000 / 30) return;
    if (cameraChanged) syncCamera();
    lastDraw = now;
    context.clearRect(0, 0, width, height);
    context.lineCap = "round";
    const time = now / 1000;
    for (const { cell, wind, rain } of projected) {
      context.save();
      context.clip(cell.clip);
      if (rain > 0) {
        const intensity = Math.min(Math.sqrt(rain) / 3, 1);
        strokeParticles(context, cell, {
          velocity: { x: cell.wind.x * 19, y: 155 + 215 * intensity },
          length: 7 + 10 * intensity,
          density: 0.00018 + 0.00058 * intensity,
          color: "rgba(207, 250, 254, 0.78)",
          shadow: "rgba(37, 99, 235, 0.48)",
        }, time);
      }
      if (wind > 0.01) {
        const speed = Math.min(18 + 5 * wind, 155);
        strokeParticles(context, cell, {
          velocity: { x: cell.wind.x * speed, y: cell.wind.y * speed },
          length: Math.min(8 + wind, 35),
          density: 0.00028,
          color: "rgba(255, 255, 255, 0.93)",
          shadow: "rgba(15, 118, 110, 0.58)",
        }, time);
      }
      context.restore();
    }
  };

  const markCameraChanged = () => { cameraChanged = true; };
  function syncMotion() {
    cancelAnimationFrame(frame);
    canvas.hidden = reducedMotion.matches;
    if (!canvas.hidden) {
      cameraChanged = true;
      frame = requestAnimationFrame(draw);
    }
  }

  map.on("move", markCameraChanged);
  map.on("resize", markCameraChanged);
  reducedMotion.addEventListener("change", syncMotion);
  syncMotion();
  return () => {
    cancelAnimationFrame(frame);
    map.off("move", markCameraChanged);
    map.off("resize", markCameraChanged);
    reducedMotion.removeEventListener("change", syncMotion);
    canvas.remove();
  };
}
