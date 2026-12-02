# Airspace data acquisition

FlightGIS uses a Nigerian airport and heliport catalog for recreational route drafts. It models a 10 km horizontal buffer around each active site and defaults to a ground-to-400 ft AGL check. Published restricted airspace, temporary restrictions, terrain, and weather remain unchecked. The geoBoundaries footprint describes the geographic scope of the airport catalog. Airport buffers can extend across that footprint.

## Source inventory

- **OurAirports.** The public country CSV exports all NG records. OurAirports releases its data to the public domain. The local import retains each source row, including records marked closed. Closed and missing sites have no active buffers. Community coverage can omit sites or lag operational changes. [Nigeria CSV](https://ourairports.com/countries/NG/airports.csv) · [Licensing](https://ourairports.com/data/)
- **geoBoundaries.** The public Nigeria ADM0 metadata links to the full, versioned GeoJSON. Local coverage uses boundary ID `NGA-ADM0-39225661`, representing 2022. Credit geoBoundaries and GRID3 Nigeria under CC BY 4.0. FlightGIS normalizes the geometry to a 2D multipolygon for coverage checks. [Nigeria ADM0 metadata](https://www.geoboundaries.org/api/current/gbOpen/NGA/ADM0/) · [GRID3 Nigeria](https://data.grid3.org/datasets/grid3-nigeria-state-boundaries/explore) · [CC BY 4.0](https://creativecommons.org/licenses/by/4.0/)
- **NCAA Part 21.** Section 21.1.1.5 is the public reference for the modeled buffer and altitude defaults. Additional conditions include VLOS, congested areas, and published airspace. FlightGIS uses the PDF as a reference. A redistribution license was not verified. [Part 21, PDF page 11](https://ncaa.gov.ng/media/l2vjnlce/nig-cars-part-21-remotely-piloted-aircraft-system.pdf#page=11)
- **Geoapify.** An API key is required for geocoding and Place Details. After approval, FlightGIS requests the exact place ID and saves Geoapify and datasource attribution with the zone. Provider terms require OpenStreetMap attribution and require Geoapify attribution on the free plan. Boundary availability varies by place. An exact place with no usable polygon requires another selection or a user-specified radius. Geoapify is a per-route lookup. [Place Details](https://apidocs.geoapify.com/docs/place-details/) · [Boundaries](https://apidocs.geoapify.com/docs/boundaries/) · [Provider terms](https://www.geoapify.com/terms-and-conditions/)
- **NAMA ENR 5.1.** NAMA's AIS products page was accessible. NCAA's AIS specification describes the coordinates, altitude limits, and activation information in ENR 5.1. A current Nigerian ENR 5.1 dataset and reuse terms were not obtained. Published prohibited, restricted, and danger areas remain unchecked. [NAMA AIS products](https://nama.gov.ng/purchasing-ais-products/) · [NCAA AIS specification](https://ncaa.gov.ng/media/dmbmncbg/nigcars-part-14-subpart-4.pdf#page=75)
- **NAMA NOTAMs.** NAMA's promulgation page was accessible. An authorized machine-readable feed and redistribution terms were not verified. Temporary restrictions remain unchecked. [NAMA NOTAMs](https://nama.gov.ng/flight-planning-and-notam-promulgation/)
- **OpenAIP.** The export index returned HTTP 200 on December 2, 2026. The returned listing contained no Nigeria entries. An unauthenticated airspace query for NG returned HTTP 403. The provider API schema lists CC BY-NC 4.0. No Nigerian export was obtained or loaded, and completeness of Nigerian airspace remains unverified. [Export index](https://www.openaip.net/data/exports) · [NG airspace API request](https://api.core.openaip.net/api/airspaces?country=NG) · [API schema](https://api.core.openaip.net/api/system/specs/v1/schema.json)

## Local load on December 2, 2026

The local database had recorded migration 007 but lacked the PostGIS extension. Migration 009 failed before changing the schema. PostGIS was restored and the failed migration marker reset to 008 after confirming the new tables were absent. The standard runner then applied migration 009.

Download commands, run from the repository root.

```sh
mkdir -p /tmp/flightgis-airspace
curl -fsSL -D /tmp/flightgis-airspace/airports.headers https://ourairports.com/countries/NG/airports.csv -o /tmp/flightgis-airspace/NG-airports.csv
curl -fsSL https://www.geoboundaries.org/api/current/gbOpen/NGA/ADM0/ -o /tmp/flightgis-airspace/NGA-ADM0.json
curl -fsSL 'https://www.geoboundaries.org/data/snapshots/1c423398df24ddf6e730b116567d2181c9782778d0459c3f3b76ca2f9f12b6bc/gbOpen/NGA/ADM0/geoBoundaries-NGA-ADM0.geojson' -o /tmp/flightgis-airspace/NGA-ADM0.geojson
```

The dry run, first import, and repeat import used the same connection and flags. Set `DATABASE_URL` to the local FlightGIS database before running from `server`.

```sh
go run ./cmd/migrate up

import_nigeria_snapshot() {
  go run ./cmd/import-airspace \
    -country NG \
    -csv /tmp/flightgis-airspace/NG-airports.csv \
    -coverage /tmp/flightgis-airspace/NGA-ADM0.geojson \
    -csv-version country-export-2026-12-02 \
    -coverage-version NGA-ADM0-39225661@1c423398df24ddf6e730b116567d2181c9782778d0459c3f3b76ca2f9f12b6bc \
    -csv-retrieved 2026-12-02 \
    -coverage-retrieved 2026-12-02 "$@"
}
import_nigeria_snapshot -dry-run
import_nigeria_snapshot
import_nigeria_snapshot
shasum -a 256 /tmp/flightgis-airspace/NG-airports.csv /tmp/flightgis-airspace/NGA-ADM0.geojson
```

- CSV SHA-256 `44e57a36f83edf778c67dc5e7a43390d125718260e26099d73ba310426d03155`
- GeoJSON SHA-256 `6a01e0b075ae00fd9c11e2196794eb0fde9e73ae3110e055f569d0e09330854a`
- All three importer reports showed 69 source records, 17 heliports, two closed sites, and 67 active zones. The snapshot is fresh until January 1, 2027 at 00:00 UTC with the default 720-hour window.
- Public UUID fingerprints before and after the repeat import matched for all three tables. Source records `341b6c176e50b90a069aea4aa1e623c6`, zones `40cd0d798d5ef0c6aefe083251c399f9`, and coverage `7d2825f8050388a55fa454fb54cd1c9e`.
- The verification queries below returned zero active buffers on closed sites, zero invalid or non-WGS84 site and zone geometries, and one valid WGS84 coverage polygon.
- Atomicity was checked by adding a NUL byte to the last CSV row's name, then running the import with `-csv /tmp/flightgis-airspace/NG-airports-invalid.csv` and `-csv-version atomic-failure-test` in place of the original values. PostgreSQL rejected the row with SQLSTATE 22021. The coverage checksum, source rows, UUIDs, and zone EWKT fingerprints matched before and after the failure.

The exact local source files and download metadata are archived under `server/airspace-snapshots/2026-12-02/`. This directory is local and ignored by Git.

## Local acceptance checks

From `server`, set `AIRSPACE_TEST_DATABASE_URL` and `CHAT_TEST_DATABASE_URL` to the local database and run `go test -count=1 ./...`. The airspace cases use the imported snapshot. The chat cases use isolated schemas. The suite passed with clear routes, bounded detours, ordered waypoints, endpoint conflicts, missing avoid boundaries, clearance, stale data, and cross-border coverage gaps.

From `client`, `pnpm lint` and `pnpm exec tsc --noEmit --incremental false` passed. A Chrome smoke test used the local PostGIS snapshot, deterministic place fixtures, and a local Mapbox test style. It verified independent pins and forms, partial approvals and duplicate rejection, reconnect, complete saved line and distance, airport zone hover, zone-only conflict display, and playback of an old two-point message.

## Production procedure

1. Archive the current and proposed snapshot files and their original retrieval dates, versions, freshness windows, metadata, and SHA-256 checksums. Use the connection for the intended database and verify the installed PostGIS extension, for example with `SELECT postgis_version();`.
2. From `server`, use `go run ./cmd/migrate up` then `go run ./cmd/migrate status`. The migration account needs permission to install PostGIS on a fresh database.
3. Run `go run ./cmd/import-airspace` with the same options shown above, substituting the proposed archive paths and manifest values. First append `-dry-run`. Compare its checksums and counts with the archive and investigate unexpected changes. Run again without `-dry-run` to publish the snapshot atomically.
4. Run the verification queries below. Confirm counts and checksums against the import report. Verify a clear recreational draft, a detour, and an out-of-coverage preview before considering the rollout complete.
5. To roll back a data load, dry-run the importer against the prior archived CSV and GeoJSON with their original versions, retrieval dates, and freshness window. Re-run without `-dry-run` and verify again. Restoring the original retrieval date preserves the correct stale status. This data rollback preserves message history and public IDs.

Use `psql "$DATABASE_URL" -v ON_ERROR_STOP=1` for production verification. Locally, the same queries were run with `docker exec flightgis psql -U postgres -d flightgis -v ON_ERROR_STOP=1`.

```sql
SELECT csv_version, csv_sha256, boundary_version, boundary_sha256,
       record_count, heliport_count, closed_count, zone_count, fresh_until,
       ST_IsValid(geom), ST_SRID(geom)
FROM airspace_dataset_coverage
WHERE source = 'OurAirports' AND country = 'NG' AND deleted_at IS NULL;

SELECT count(*) AS source_records,
       count(*) FILTER (WHERE r.kind = 'heliport') AS heliports,
       count(*) FILTER (WHERE r.kind = 'closed') AS closed,
       count(*) FILTER (WHERE z.id IS NOT NULL AND z.deleted_at IS NULL) AS active_zones,
       count(*) FILTER (WHERE r.kind = 'closed' AND z.id IS NOT NULL AND z.deleted_at IS NULL)
         AS active_closed_buffers,
       count(*) FILTER (WHERE NOT ST_IsValid(r.geom) OR ST_SRID(r.geom) <> 4326
         OR (z.id IS NOT NULL AND (NOT ST_IsValid(z.geom) OR ST_SRID(z.geom) <> 4326)))
         AS invalid
FROM airspace_source_records r
LEFT JOIN airspace_keep_out_zones z ON z.source_record_id = r.id
WHERE r.source = 'OurAirports' AND r.country = 'NG' AND r.deleted_at IS NULL;

SELECT 'sources', count(*), md5(string_agg(id_external::text, ',' ORDER BY feature_id))
FROM airspace_source_records WHERE source = 'OurAirports' AND country = 'NG' AND deleted_at IS NULL
UNION ALL
SELECT 'zones', count(*), md5(string_agg(z.id_external::text, ',' ORDER BY r.feature_id))
FROM airspace_keep_out_zones z JOIN airspace_source_records r ON r.id = z.source_record_id
WHERE r.source = 'OurAirports' AND r.country = 'NG' AND z.deleted_at IS NULL
UNION ALL
SELECT 'coverage', count(*), md5(string_agg(id_external::text, ',' ORDER BY country))
FROM airspace_dataset_coverage WHERE source = 'OurAirports' AND country = 'NG' AND deleted_at IS NULL;
```
