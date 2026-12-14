import { useRef, useState } from "react";
import { Popover } from "@base-ui/react/popover";
import { X } from "lucide-react";
import FlightGISLogo from "@/components/flightgis-logo";

const COVERAGE = [
  { label: "Published KOZ", countries: ["UK", "Sweden (partial)", "US (partial)"] },
  { label: "Airport buffers", countries: ["Nigeria"] },
  { label: "Airport inventory", countries: ["Rwanda", "Côte d’Ivoire", "South Africa"] },
];

const COUNTRY_COUNT = COVERAGE.reduce((count, { countries }) => count + countries.length, 0);

export default function AirspaceCoverageBanner() {
  const [dismissed, setDismissed] = useState(false);
  const pillRef = useRef<HTMLDivElement>(null);

  if (dismissed) return null;

  return (
    <div
      ref={pillRef}
      className="relative z-10 flex max-w-full shrink-0 self-center rounded-full border border-white/60 bg-white/75 text-neutral-900 shadow-lg backdrop-blur-md"
    >
      <Popover.Root>
        <Popover.Trigger
          className="flex min-h-11 cursor-pointer items-center gap-2 rounded-l-full px-2 text-xs whitespace-nowrap hover:bg-neutral-900/5 focus-visible:outline-2 focus-visible:outline-neutral-500"
        >
          <span className="rounded-full bg-white p-1.5">
            <FlightGISLogo aria-hidden="true" className="size-4" />
          </span>
          <span className="font-medium lg:hidden">Airspace coverage · {COUNTRY_COUNT} countries</span>
          <span className="sr-only max-lg:hidden">Airspace coverage</span>
          <span className="hidden items-center divide-x divide-neutral-300 lg:flex">
            {COVERAGE.map(({ label, countries }) => (
              <span key={label} className="px-3 first:pl-0 last:pr-0">
                <span className="font-semibold">{label}</span>{" "}
                <span className="text-neutral-700">{countries.join(", ")}</span>
              </span>
            ))}
          </span>
        </Popover.Trigger>
        <Popover.Portal>
          <Popover.Positioner anchor={pillRef} sideOffset={8} className="z-50">
            <Popover.Popup className="w-max max-w-[calc(100vw_-_1.5rem)] rounded-2xl border border-white/60 bg-white/95 p-4 text-sm text-neutral-900 shadow-lg backdrop-blur-md">
              <Popover.Title className="font-semibold">Airspace coverage</Popover.Title>
              <dl className="mt-2 grid gap-2">
                {COVERAGE.map(({ label, countries }) => (
                  <div key={label}>
                    <dt className="font-medium">{label}</dt>
                    <dd className="text-neutral-700">{countries.join(", ")}</dd>
                  </div>
                ))}
              </dl>
            </Popover.Popup>
          </Popover.Positioner>
        </Popover.Portal>
      </Popover.Root>
      <button
        type="button"
        aria-label="Dismiss airspace coverage banner"
        className="grid min-h-11 w-11 shrink-0 cursor-pointer place-items-center rounded-r-full hover:bg-neutral-900/5 focus-visible:outline-2 focus-visible:outline-neutral-500"
        onClick={() => setDismissed(true)}
      >
        <X aria-hidden="true" className="size-4" />
      </button>
    </div>
  );
}
