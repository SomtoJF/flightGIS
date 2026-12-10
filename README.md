# FlightGIS

FlightGIS is a drone survey planning workspace with an interactive map and an AI chat assistant. Ask for help planning a survey, building a preflight checklist, or previewing a route between named places. The map and chat sit side by side, so you can check locations while refining a plan.

## Screenshots

### Route preview

![FlightGIS showing a route across Lagos, the map item controls, and a Play route button in chat](docs/screenshots/route-preview.webp)

### Location approval

![FlightGIS showing two endpoint pins on the map and a chat form for approving location matches](docs/screenshots/location-approval.webp)

Both screenshots use sample chat data in the running app.

## How it works

1. Ask for a route, for example, “Preview a drone route from the National Theatre to Lekki in Lagos.”
2. When a place name has multiple matches, select the correct location in chat. The map previews your selection before you approve it.
3. Once both endpoints are resolved, FlightGIS draws a direct line and reports its distance. Use **Play route** on a saved message to replay it.

Click the map to drop pins manually when it is free of chat overlays. The controls beside the zoom slider let you remove pins or routes individually. **Clear map** removes all overlays. Sign in to revisit or pin saved conversations.

Route previews show straight-line distance. Airspace and weather are unchecked.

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

In a second terminal, start the client from the repository root.

```sh
cd client
pnpm install --frozen-lockfile
pnpm dev
```

Open `http://localhost:3000` and create an account. The API listens on port 4000. If you change the client origin or API port, set `CLIENT_ORIGIN` or `PORT` in `server/.env` and update `NEXT_PUBLIC_API_URL` as needed.

## Project structure

- [client/](client/) contains the Next.js and React UI, Mapbox GL map, and WebSocket chat client.
- [server/](server/) contains the Go and Gin API, OpenRouter agent, and Geoapify location lookup. PostgreSQL stores user accounts, conversations, and route previews.
- [server/migrations/](server/migrations/) contains the SQL schema migrations.

## Checks

```sh
(cd client && pnpm lint)
(cd client && pnpm exec tsc --noEmit --incremental false)
(cd server && go test ./...)
```
