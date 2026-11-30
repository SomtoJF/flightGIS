import type { ComponentProps } from "react";
import { cn } from "@/lib/utils";

export default function FlightGISLogo({
  className,
  ...props
}: ComponentProps<"svg">) {
  return (
    <svg
      className={cn("size-8 text-foreground", className)}
      viewBox="0 0 32 32"
      role="img"
      aria-label="FlightGIS"
      fill="none"
      stroke="currentColor"
      strokeWidth="1.65"
      strokeLinecap="round"
      strokeLinejoin="round"
      {...props}
    >
      <path d="M4.5 13.3 28.5 3.5l-7.9 22.3-7.2-7.2-4 3.3.4-6.2-5.3-2.4Z" />
      <path d="m9.8 15.7 13-8-9.4 10.9" />
      <path d="M3.5 28.5c2.9-.1 5.6-1.9 7.2-4.1" strokeDasharray="1 2.7" />
    </svg>
  );
}
