import type { RouteWeather } from "@/lib/chat-route";
import { weatherHours, type WeatherView } from "@/lib/map-weather";

export function defaultWeatherView(weather: RouteWeather): WeatherView {
  const departureHour = new Date(weather.departureAt);
  departureHour.setUTCMinutes(0, 0, 0);
  return { hour: departureHour.toISOString().replace(".000Z", "Z"), wind: false, precipitation: false };
}

export default function RouteWeatherControls({ weather, view, onChange }: {
  weather: RouteWeather;
  view: WeatherView;
  onChange: (view: WeatherView) => void;
}) {
  const hours = weatherHours(weather);
  const selected = hours.find((hour) => Date.parse(hour) === Date.parse(view.hour));
  const source = weather.cells?.[0]?.source.provider;
  return (
    <fieldset className="absolute top-4 left-4 z-10 grid max-w-[calc(100%-9rem)] gap-2 rounded-xl border bg-background/95 px-3 py-2 text-xs shadow-lg">
      <legend className="sr-only">Route weather</legend>
      <div className="flex flex-wrap gap-x-3 gap-y-1">
        <label className="flex items-center gap-1.5">
          <input type="checkbox" checked={view.wind} onChange={(event) => onChange({ ...view, wind: event.target.checked })} />
          Wind
        </label>
        <label className="flex items-center gap-1.5">
          <input type="checkbox" checked={view.precipitation} onChange={(event) => onChange({ ...view, precipitation: event.target.checked })} />
          Precipitation
        </label>
      </div>
      <select
        aria-label="Forecast hour"
        className="min-w-0 rounded-md border bg-background px-1 py-1"
        value={selected ?? view.hour}
        onChange={(event) => onChange({ ...view, hour: event.target.value })}
      >
        {!selected && <option value={view.hour}>Departure hour · no sample</option>}
        {hours.map((hour) => (
          <option key={hour} value={hour}>{new Date(hour).toISOString().slice(0, 16).replace("T", " ")} UTC</option>
        ))}
      </select>
      <span className="text-muted-foreground">FlightGIS sampling areas · 0.25°</span>
      {source && <span className="text-muted-foreground">{source}{view.wind && ` · ${weather.windHeightMeters.toFixed(1)} m AGL`}</span>}
    </fieldset>
  );
}
