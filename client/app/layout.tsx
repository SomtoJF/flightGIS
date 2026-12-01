import type { Metadata } from "next";
import { Geist, Geist_Mono, Inter } from "next/font/google";
import "./globals.css";
import { cn } from "@/lib/utils";
import QueryProvider from "@/components/query-provider";
import { siteUrl } from "@/lib/site-url";

const inter = Inter({subsets:['latin'],variable:'--font-sans'});

const geistSans = Geist({
  variable: "--font-geist-sans",
  subsets: ["latin"],
});

const geistMono = Geist_Mono({
  variable: "--font-geist-mono",
  subsets: ["latin"],
});

const siteName = "FlightGIS";
const title = "FlightGIS | Interactive Maps & AI Chat";
const description =
  "Explore an interactive map and ask questions about locations with FlightGIS AI chat.";
const socialImage = {
  url: "/flightgis-social.png",
  width: 1200,
  height: 630,
  alt: "FlightGIS paper-plane logo with Interactive Maps & AI Chat",
};

export const metadata: Metadata = {
  title,
  description,
  robots: { index: Boolean(siteUrl), follow: Boolean(siteUrl) },
  ...(siteUrl && {
    metadataBase: siteUrl,
    alternates: { canonical: "/" },
    openGraph: {
      type: "website",
      url: "/",
      siteName,
      title,
      description,
      images: [socialImage],
    },
    twitter: {
      card: "summary_large_image",
      title,
      description,
      images: [socialImage],
    },
  }),
};

export default function RootLayout({ children }: LayoutProps<"/">) {
  return (
    <html
      lang="en"
      className={cn("h-full", "antialiased", geistSans.variable, geistMono.variable, "font-sans", inter.variable)}
    >
      <body className="min-h-full flex flex-col">
        <QueryProvider>{children}</QueryProvider>
      </body>
    </html>
  );
}
