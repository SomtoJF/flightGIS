# Airspace data acquisition

This runbook covers [Nigeria airport buffers](#source-inventory) and [UK published drone restrictions](#uk-source-inventory).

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

## UK source inventory

- **NATS AIS.** The UK UAS Flight Restrictions dataset publishes permanent restrictions from UK AIP ENR 5.1. FlightGIS loads the AIXM 5.1 XML and uses its published boundaries, altitude references, and activation metadata. NATS publishes the dataset every 28 days. Temporary restrictions are published through NOTAMs or AIP Supplements. [Digital downloads](https://nats-uk.ead-it.com/cms-nats/opencms/en/Publications/digital-datasets/) · [Restriction guidance](https://nats-uk.ead-it.com/cms-nats/opencms/en/uas-restriction-zones)
- **Reuse.** NATS terms permit incorporating content into a value-added service subject to their conditions and restrict redistribution of original AIS products. Keep the source archives in the local, Git-ignored snapshot directory or equivalent private release storage. FlightGIS serves converted polygons with NATS AIS attribution. [NATS AIS terms](https://nats-uk.ead-it.com/cms-nats/opencms/en/agb/)
- **geoBoundaries.** Coverage uses the pinned 2021 UK ADM0 land boundary, `GBR-ADM0-16061897`. Credit geoBoundaries and Eurostat under CC BY 4.0. The importer retains every NATS polygon, including restrictions that extend beyond this coverage footprint. A route over water or outside the land footprint can report partial or unavailable coverage. [UK ADM0 metadata](https://www.geoboundaries.org/api/current/gbOpen/GBR/ADM0/) · [CC BY 4.0](https://creativecommons.org/licenses/by/4.0/)

The importer samples arcs and circles for PostGIS and joins them to published endpoints. It clips referenced coastline curves to the adjoining anchors. Route drafts conservatively avoid potentially applicable restrictions when altitude or activation is unresolved. Terrain, pressure corrections, live activation, and temporary restrictions are outside this snapshot check. The KML archive is retained for visual comparison.

## UK local load on December 10, 2026

Run the download commands from the repository root.

```sh
snapshot=server/airspace-snapshots/2026-12-10-uk
nats=https://nats-uk.ead-it.com/cms-nats/export/sites/default/en/Publications/digital-datasets/UAS_AREA_1
boundary=https://www.geoboundaries.org/data/snapshots/1c423398df24ddf6e730b116567d2181c9782778d0459c3f3b76ca2f9f12b6bc/gbOpen/GBR/ADM0
mkdir -p "$snapshot"
curl -fsSL "$nats/EG_UAS_FR_DS_AREA1_FULL_20261126_XML_CORR1.zip" -o "$snapshot/EG_UAS_FR_DS_AREA1_FULL_20261126_XML_CORR1.zip"
curl -fsSL "$nats/EG_UAS_FR_DS_AREA1_FULL_20261126_KML_CORR1.zip" -o "$snapshot/EG_UAS_FR_DS_AREA1_FULL_20261126_KML_CORR1.zip"
curl -fsSL https://www.geoboundaries.org/api/current/gbOpen/GBR/ADM0/ -o "$snapshot/GBR-ADM0.json"
curl -fsSL "$boundary/geoBoundaries-GBR-ADM0.geojson" -o "$snapshot/geoBoundaries-GBR-ADM0.geojson"
```

Set `DATABASE_URL` to local FlightGIS. This database already had PostGIS and the airspace tables. Use `go run ./cmd/migrate up` from `server` when setting up a fresh database. Run the importer from `server`.

```sh
snapshot=airspace-snapshots/2026-12-10-uk

import_uk_snapshot() {
  go run ./cmd/import-uk-airspace \
    -aixm "$snapshot/EG_UAS_FR_DS_AREA1_FULL_20261126_XML_CORR1.zip" \
    -coverage "$snapshot/geoBoundaries-GBR-ADM0.geojson" \
    -coverage-version GBR-ADM0-16061897@1c423398df24ddf6e730b116567d2181c9782778d0459c3f3b76ca2f9f12b6bc \
    -effective 2026-11-26 \
    -fresh-until 2026-12-24 \
    -retrieved 2026-12-10 \
    -coverage-retrieved 2026-12-10 "$@"
}

import_uk_snapshot -dry-run
import_uk_snapshot
import_uk_snapshot
```

- AIXM ZIP SHA-256 `3a6c1859aff8b387df004fd4d9fcef3195c1ab2733c2fef3687a402061fa1ef5`. The XML matched its publisher SHA-256 `67dbc8446ee5cf6acbb1702b572a6f039f1840a787a0839288231cf439736bed`.
- KML ZIP SHA-256 `fb0cc9953d3d308e45de1197a45de9fe067085d1e9f74fc7c2629d4d0c3c39a8`. The KMZ matched its publisher checksum. UK coverage GeoJSON SHA-256 `d6489e2a3bed819dd2eec9efeb333c3651244b71a3f55b7bd05bb44115f75135`.
- The dry run, initial load, and repeat import each reported 1,069 source records and 1,069 valid WGS84 keep-out geometries. Source categories were 848 restricted, 219 danger, and 2 prohibited. Coverage becomes stale at 00:00 UTC on December 24, 2026.
- A test archive with an unsupported geometry operation in the last record and a matching internal checksum failed after processing the preceding records. The repeat import and failed load preserved these fingerprints: source UUIDs `f033166332024718554edca87cb9f75b`, zone UUIDs and geometries `a57971410cb29c88f0ba1ea5b8e50c66`, and coverage UUID and geometry `1f9ec976d5caf3c898e34a71ba359dcd`.
- The local archives and source metadata are under `server/airspace-snapshots/2026-12-10-uk/`, which is ignored by Git.

### UK acceptance and verification

The Go suite passed with both catalogs, including a clear UK draft, a detour around a runway protection zone, conservative avoidance of a restriction with unresolved activation, stale coverage, and a cross-border route. A Chrome smoke test replayed the full local UK payload through the existing chat map and loaded all 1,069 polygons into Mapbox.

Set `UK_AIRSPACE_TEST_DATABASE_URL` to a database with this snapshot and run `go test -count=1 ./internal/airspace -run TestImportedUKRoutes` from `server`. For regressions, also set `AIRSPACE_TEST_DATABASE_URL` and `CHAT_TEST_DATABASE_URL` and run `go test -count=1 ./...`.

Use `psql "$DATABASE_URL" -v ON_ERROR_STOP=1` or the local container equivalent. The shared coverage table stores the AIXM XML hash and version in its legacy `csv_sha256` and `csv_version` columns.

```sql
SELECT csv_version, csv_sha256, boundary_version, boundary_sha256,
       record_count, zone_count, fresh_until, ST_IsValid(geom), ST_SRID(geom)
FROM airspace_dataset_coverage
WHERE source = 'NATS AIS' AND country = 'GB' AND deleted_at IS NULL;

SELECT r.kind, count(*) AS records,
       count(z.id) AS active_zones,
       count(*) FILTER (WHERE NOT ST_IsValid(z.geom) OR ST_SRID(z.geom) <> 4326) AS invalid_zones
FROM airspace_source_records r
LEFT JOIN airspace_keep_out_zones z ON z.source_record_id = r.id AND z.deleted_at IS NULL
WHERE r.source = 'NATS AIS' AND r.country = 'GB' AND r.deleted_at IS NULL
GROUP BY r.kind ORDER BY r.kind;

SELECT 'coverage', md5(id_external::text || ST_AsEWKT(geom))
FROM airspace_dataset_coverage WHERE source = 'NATS AIS' AND country = 'GB' AND deleted_at IS NULL
UNION ALL
SELECT 'records', md5(string_agg(id_external::text, ',' ORDER BY feature_id))
FROM airspace_source_records WHERE source = 'NATS AIS' AND country = 'GB' AND deleted_at IS NULL
UNION ALL
SELECT 'zones', md5(string_agg(z.id_external::text || ST_AsEWKT(z.geom), ',' ORDER BY r.feature_id))
FROM airspace_keep_out_zones z JOIN airspace_source_records r ON r.id = z.source_record_id
WHERE r.source = 'NATS AIS' AND r.country = 'GB' AND z.deleted_at IS NULL AND r.deleted_at IS NULL;
```

### UK production refresh and rollback

1. On each AIRAC cycle, archive the corrected current AIXM ZIP, boundary file, source URLs, release and retrieval dates, next effective date, and checksums. Verify PostGIS and migration status on the target database.
2. Run the UK importer with `-dry-run` and compare counts, category changes, checksums, and the coverage date against the archived release. After the new release takes effect, run it again to publish atomically.
3. Run the verification queries. Exercise a countrywide UK zone request, a clear route, and a detour with the new data before completing rollout.
4. To restore a previous release, dry-run and reimport its archived files with their original dates and checksum. Verify fingerprints and freshness again. Restoring an expired snapshot preserves its stale status. On a first-load rollback, soft-delete the `NATS AIS`/`GB` source rows, related zones, and coverage row in one transaction. A subsequent import restores the same UUIDs.

## UK tall-structure catalog

NATS ENR 5.4 publishes reported structures from 100 m AGL in its Area 1 dataset. Use the XML ZIP with the publisher checksum. The supplied coverage polygon determines where FlightGIS reports coverage. The pinned UK ADM0 land boundary covers the UK land footprint. Use a boundary that includes the Crown Dependencies to report coverage there. [NATS digital datasets](https://nats-uk.ead-it.com/cms-nats/opencms/en/Publications/digital-datasets/) · [CAA obstacle data](https://www.caa.co.uk/commercial-industry/airspace/event-and-obstacle-notification/distribution-of-obstacle-data/)

From `server`, set `DATABASE_URL` and run the importer. Substitute the dates and archive for the release being loaded.

```sh
go run ./cmd/import-uk-airspace -obstacles \
  -aixm EG_OBS_DS_AREA1_FULL_20261126_XML.zip \
  -coverage airspace-snapshots/2026-12-10-uk/geoBoundaries-GBR-ADM0.geojson \
  -coverage-version 'geoBoundaries · Eurostat · CC BY 4.0' \
  -effective 2026-11-26 -fresh-until 2026-12-24 \
  -retrieved 2026-12-12 -coverage-retrieved 2026-12-10 -dry-run
```

Review the record count and checksums, then remove `-dry-run` to publish. A failed import leaves the previous snapshot active. Stale snapshots still supply obstacle buffers. The route reports the coverage and effective date separately from airspace and terrain.

## Terrain routing verification

The server container builds with `-tags gdal` and includes native GDAL. Local builds with GDAL headers and `pkg-config` can use `go run -tags gdal ./cmd`. Routes use a 30 m wide corridor over the Copernicus GLO-30 digital surface model. Height above takeoff uses the modeled surface at launch. [Copernicus DEM data](https://registry.opendata.aws/copernicus-dem/)

With the cited UK obstacle snapshot loaded, set `UK_OBSTACLE_TEST_DATABASE_URL` to the smoke database and run the live checks from a GDAL-enabled build environment.

```sh
FLIGHTGIS_DEM_SMOKE=1 go test -tags gdal ./internal/airspace -run '^TestLiveUKTerrainAndObstacles$' -count=1 -v
```
