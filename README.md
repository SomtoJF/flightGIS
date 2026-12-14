# FlightGIS

**[Open the live app](https://flight.somtochukwu.com)**

Plan a drone flight in plain language, review the route and elevation profile, and see how forecast winds change your arrival time. FlightGIS combines an AI assistant with a route planner that checks available airspace, terrain and weather data.

## Features

| Feature | What you can do |
| --- | --- |
| AI route planning | Describe a trip, approve location matches on the map and add ordered waypoints. |
| Airspace-aware routing | Route around known keep-out zones and custom exclusion areas, with extra clearance if needed. |
| Terrain-aware routing | Set a minimum terrain clearance, review the elevation profile and see the tightest modeled clearance along the route. |
| Coverage by location | Ask which terrain, airport and published keep-out zone datasets cover a named place or exact coordinates. |
| Weather-aware routing | Sample hourly forecasts along the route and search for a detour when winds exceed your limit. |
| Wind-adjusted ETA | See how wind speed and direction affect groundspeed, flight time and estimated arrival. |
| Drone-specific planning | Look up an exact model using public manufacturer specifications and review the cited sources. |
| Interactive weather | Toggle wind and precipitation layers and step through hourly forecasts. |
| Interactive maps | Replay a route, inspect zones and drop pins manually. |
| Conversation history | Reopen saved chats and reuse planning inputs to compare routes or departure times. |

For a weather check, provide a departure time with time zone, flight altitude, cruise airspeed and wind limit. Give the assistant the exact aircraft model to look up published values. A speed used in a manufacturer’s endurance test is not necessarily a recommended cruise speed. Supply your own planning values for any undocumented metrics.

## Peak District planning demo

### Airspace and terrain

![Three pins mark a blue route from Long Hill via Buxton to Oakamoor. The route bends east of two red keep-out zones, with DJI Mavic 3E inputs and an open elevation profile in chat.](docs/screenshots/peak-district-route.webp)

Planning demo. The 32.65 km draft goes from Long Hill via Buxton to the Beehive Guest House in Oakamoor. It detours east of the mapped Harpur Hill and Upper Hulme restrictions and shows the Copernicus GLO-30 elevation profile at 350 ft AGL.

### Weather-aware ETA

![Wind streaks and falling rain animate over the same three-pin route. Both weather layers are enabled, and the chat shows the DJI Mavic 3E and wind-adjusted ETA.](docs/screenshots/peak-district-weather.gif)

Planning demo. The overlay shows the 05:00 UTC forecast on 16 December 2026. For a 05:15 UTC departure, the planner estimates arrival at 06:13 UTC after about 58 minutes, using 12 m/s assumed cruise airspeed and a 12 m/s planning wind limit. [Open-Meteo GFS](https://open-meteo.com/en/docs/gfs-api)

Both captures replay the planner’s output with sample chat text. DJI’s 12 m/s wind resistance figure applies to takeoff and landing. The modeled duration exceeds the Mavic 3E’s published maximum flight time. [DJI Mavic 3E specifications](https://enterprise.dji.com/mavic-3-enterprise/specs)

## Airspace and terrain coverage

Airspace coverage depends on the snapshots loaded on the server. In chat, ask “What terrain, airport, and keep-out zone coverage do you have for Edinburgh?” to get separate results for that point, with catalog freshness dates where available. Route drafts report coverage along the route. Direct previews skip airspace, terrain and weather checks.

### Global

- **Terrain.** Copernicus GLO-30, where tiles are available. The roughly 30 m surface model includes vegetation and buildings. [Copernicus dataset notes](https://copernicus-dem-30m.s3.amazonaws.com/readme.html)

### Nigeria

- **Airports and heliports.** The imported OurAirports catalog supplies active sites with 10 km buffers. Sites may be missing or outdated.
- **Published keep-out zones.** No imported catalog.
- **Tall structures.** No imported catalog.

### United Kingdom

- **Airports and heliports.** No imported OurAirports catalog.
- **Published keep-out zones.** NATS AIS supplies permanent UAS restrictions from UK AIP ENR 5.1. The planner conservatively avoids zones when altitude or activation is uncertain. The imported footprint follows the UK land boundary, so coverage can be partial over water.
- **Tall structures.** When the NATS ENR 5.4 Area 1 snapshot is loaded, the route planner can buffer reported obstacles at least 100 m above the surface. Route results report obstacle coverage separately. [UK CAA obstacle data](https://www.caa.co.uk/commercial-industry/airspace/event-and-obstacle-notification/distribution-of-obstacle-data/)

### Five-country production release

OurAirports inventories are point records. Counts include closed sites. Coverage uses pinned geoBoundaries footprints.

| Country | Airport and heliport inventory | Published restrictions | Geographic gaps |
| --- | ---: | --- | --- |
| Sweden | 283 records, 33 heliports | 190 LFV restriction and danger areas. Partial coverage. | Gaps over water, including parts of central Stockholm. |
| United States | 32,744 records, 8,229 heliports | 2,860 FAA full-time national security and prohibited or restricted SUA polygons. Partial coverage. | Offshore airspace and dependencies beyond the pinned U.S. ADM0 footprint. |
| Rwanda | 9 records, 0 heliports | Unavailable. | Airport inventory within the ADM0 footprint. Published restrictions unavailable countrywide. |
| Côte d’Ivoire | 32 records, 1 heliport | Unavailable. | Airport inventory within the ADM0 footprint. Published restrictions unavailable countrywide. |
| South Africa | 693 records, 52 heliports | Unavailable. | Airport inventory within the ADM0 footprint. Published restrictions unavailable countrywide. |

Restrictions in Rwanda, Côte d’Ivoire and South Africa await effective-edition and routing reuse verification. Live activation, temporary restrictions such as NOTAMs, and flight clearance remain unchecked. [Sources, attribution, and import guide](docs/airspace-data-acquisition.md)

## Local setup

You’ll need Node.js 20.9 or newer, pnpm 10.20.0, Go 1.26.10 or newer, and Docker with Compose. Get a public Mapbox token for the map, an OpenRouter API key for chat, and a Geoapify API key for location lookup.

Put the API settings in `server/.env`.

```dotenv
DATABASE_URL=postgres://postgres:root@localhost:5432/flightgis?sslmode=disable
AUTH_JWT_SECRET=replace-with-a-long-random-secret
OPENROUTER_API_KEY=replace-with-your-key
GEOAPIFY_API_KEY=replace-with-your-key
```

Weather uses Open-Meteo GFS seamless forecasts. Local non-commercial use needs no key. For commercial use, set `OPEN_METEO_API_KEY`. Set `OPEN_METEO_ENDPOINT` to override the default forecast URL, including when using a self-hosted provider. A key selects Open-Meteo's customer endpoint by default.

Set `SERPER_API_KEY` to enable web search and drone specification lookup in chat.

Put the browser settings in `client/.env.local`.

```dotenv
NEXT_PUBLIC_API_URL=http://localhost:4000
NEXT_PUBLIC_MAPBOX_ACCESS_TOKEN=replace-with-your-public-token
```

Install native GDAL with its headers and `pkg-config`, then start the API from the repository root. The migration command starts PostgreSQL with PostGIS and applies the schema.

```sh
cd server
set -a
. ./.env
set +a
make migrate-up
CGO_ENABLED=1 go run -tags gdal ./cmd
```

To enable local airspace checks, follow the [snapshot import instructions](docs/airspace-data-acquisition.md) for Nigeria or the UK. Migrations alone leave the catalogs empty.

In a second terminal, start the client from the repository root.

```sh
cd client
pnpm install --frozen-lockfile
pnpm dev
```

Open `http://localhost:3000` and create an account. The API listens on port 4000. If you change the client origin or API port, set `CLIENT_ORIGIN` or `PORT` in `server/.env` and update `NEXT_PUBLIC_API_URL` as needed.

## Project structure

- [client/](client/) contains the Next.js and React UI, Mapbox GL map, and WebSocket chat client.
- [server/](server/) contains the Go and Gin API, OpenRouter agent, and Geoapify location lookup. The planner uses PostGIS for zone checks and Open-Meteo for weather. PostgreSQL stores user accounts, conversations, and route previews.
- [server/migrations/](server/migrations/) contains the SQL schema migrations.

## Checks

```sh
(cd client && pnpm lint)
(cd client && pnpm exec tsc --noEmit --incremental false)
(cd server && go test ./...)
```
