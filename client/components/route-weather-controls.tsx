import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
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
  const items = hours.map((hour) => ({
    value: hour,
    label: `${new Date(hour).toISOString().slice(0, 16).replace("T", " ")} UTC`,
  }));
  if (!selected) items.unshift({ value: view.hour, label: "Departure hour · no sample" });
  const source = weather.cells?.[0]?.source.provider;
  return (
    <section aria-label="Weather" className="grid w-44 shrink-0 gap-1.5 self-start border-l border-neutral-300 pl-2 text-xs">
      <h2 className="font-semibold">Weather</h2>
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
      <Select
        items={items}
        value={selected ?? view.hour}
        onValueChange={(hour) => { if (hour !== null) onChange({ ...view, hour }); }}
        modal={false}
      >
        <SelectTrigger aria-label="Forecast hour" size="sm" className="w-full min-w-0 bg-background text-xs">
          <SelectValue />
        </SelectTrigger>
        <SelectContent alignItemWithTrigger={false}>
          {items.map(({ value, label }) => (
            <SelectItem key={value} value={value} className="text-xs">{label}</SelectItem>
          ))}
        </SelectContent>
      </Select>
      <span className="text-muted-foreground">FlightGIS sampling areas · 0.25°</span>
      {source && <span className="text-muted-foreground">{source}{view.wind && ` · ${weather.windHeightMeters.toFixed(1)} m AGL`}</span>}
    </section>
  );
}
