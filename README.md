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

## A flight across Lagos

### Airspace-aware routing

![Blue route between two Lagos pins bending north around overlapping red airport and heliport buffers, with the route summary in chat](docs/screenshots/lagos-airspace-detour.webp)

The direct path crosses the Murtala Muhammed International Airport and Maryland Heliport buffers. With 350 m of extra clearance, the planner finds a 33.32 km route north of both.

### Weather-aware ETA

![Wind overlay and hourly forecast controls on the same Lagos route alongside aircraft settings and estimated arrival in chat](docs/screenshots/lagos-wind-eta.webp)

For an 08:00 UTC departure on 12 December 2026, forecast winds stay below the 12 m/s limit. At 15 m/s cruise airspeed, the trip takes about 34 minutes instead of 37 in still air. Estimated arrival is 08:34 UTC.

Both captures replay the planner’s output with sample chat text, imported OurAirports zones and an Open-Meteo GFS forecast.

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

Catalog coverage boundaries come from geoBoundaries (GRID3 Nigeria and Eurostat, CC BY 4.0). Live activation, temporary restrictions such as NOTAMs, and flight clearance remain unchecked. [Airspace data and import guide](docs/airspace-data-acquisition.md)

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

Start the API from the repository root. The migration command starts PostgreSQL with PostGIS and applies the schema.

```sh
cd server
set -a
. ./.env
set +a
make migrate-up
go run ./cmd
```

To enable local airspace checks, follow the [snapshot import instructions](docs/airspace-data-acquisition.md) for Nigeria or the UK. Migrations alone leave the catalogs empty.

To enable local elevation checks, install native GDAL with its headers and `pkg-config`, then run `go run -tags gdal ./cmd` from `server`.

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
