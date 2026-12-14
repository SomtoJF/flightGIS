package airspace

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/somtoJF/flightGIS/internal/model"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func TestManifestReconciliation(t *testing.T) {
	dsn := os.Getenv("AIRSPACE_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("AIRSPACE_TEST_DATABASE_URL with migrated PostGIS is required")
	}
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	tx := db.WithContext(t.Context()).Begin()
	t.Cleanup(func() { tx.Rollback() })
	ctx := t.Context()
	effective := time.Now().Add(-time.Hour).UTC()
	dir := t.TempDir()
	footprint := []byte(`{"type":"Polygon","coordinates":[[[9,-31],[11,-31],[11,-29],[9,-29],[9,-31]]]}`)
	write := func(path string, contents []byte) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, path), contents, 0600); err != nil {
			t.Fatal(err)
		}
	}
	write("footprint.json", footprint)
	manifest := catalogManifest{
		DatasetID: "manifest-reconciliation-test", Country: "ZZ", DatasetType: publishedRestrictions,
		Publisher: "Test publisher", Attribution: "Test restrictions", BoundaryAttribution: "Test boundary",
		Footprint:   manifestFile{Path: "footprint.json", Version: "test", SHA256: checksum(footprint), RetrievedAt: effective},
		EffectiveAt: &effective, FreshUntil: effective.Add(48 * time.Hour), VerifiedRestrictionCoverage: true,
	}
	valid := `[[9.9,-30.1],[10.1,-30.1],[10.1,-29.9],[9.9,-29.9],[9.9,-30.1]]`
	invalid := `[[9.9,-30.1],[10.1,-29.9],[10.1,-30.1],[9.9,-29.9],[9.9,-30.1]]`
	feature := func(id, ring string) string {
		return `{"type":"Feature","id":"` + id + `","geometry":{"type":"Polygon","coordinates":[` + ring +
			`]},"properties":{"name":"Test zone","kind":"prohibited","floor":{"feet":0,"reference":"SFC"},` +
			`"ceiling":{"feet":400,"reference":"AGL"},"activation":"Continuous","activationUnknown":false}}`
	}
	writeVersion := func(version, features string) string {
		t.Helper()
		data := []byte(`{"type":"FeatureCollection","features":[` + features + `]}`)
		write("data.json", data)
		manifest.Data = manifestFile{Path: "data.json", Version: version, SHA256: checksum(data), RetrievedAt: effective}
		payload, err := json.Marshal(manifest)
		if err != nil {
			t.Fatal(err)
		}
		write("manifest.json", payload)
		return filepath.Join(dir, "manifest.json")
	}
	fingerprint := func() string {
		t.Helper()
		var got string
		err := tx.Raw(`SELECT COALESCE(string_agg(concat_ws(':', c.id_external, c.csv_version,
			r.feature_id, r.id_external, z.id_external), ',' ORDER BY r.feature_id), '')
			FROM airspace_dataset_coverage c JOIN airspace_source_records r USING (source,country)
			JOIN airspace_keep_out_zones z ON z.source_record_id=r.id
			WHERE c.source=? AND c.country=? AND c.deleted_at IS NULL AND r.deleted_at IS NULL AND z.deleted_at IS NULL`,
			manifest.DatasetID, manifest.Country).Row().Scan(&got)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	first := writeVersion("first", feature("one", valid)+","+feature("two", valid))
	if _, err := ImportManifest(ctx, tx, first, true); err != nil || fingerprint() != "" {
		t.Fatalf("dry run mutated catalog or failed: %v", err)
	}
	if report, err := ImportManifest(ctx, tx, first, false); err != nil || report.Zones != 2 {
		t.Fatalf("first load: %+v, %v", report, err)
	}
	before := fingerprint()
	if _, err := ImportManifest(ctx, tx, first, false); err != nil || fingerprint() != before {
		t.Fatalf("repeat load changed public IDs: %v", err)
	}
	broken := writeVersion("broken", feature("three", valid)+","+feature("broken", invalid))
	if _, err := ImportManifest(ctx, tx, broken, false); err == nil || fingerprint() != before {
		t.Fatalf("invalid geometry should roll back the entire catalog, got %v", err)
	}
	write("data.json", []byte("checksum mismatch"))
	if _, err := ImportManifest(ctx, tx, broken, false); err == nil || fingerprint() != before {
		t.Fatalf("checksum mismatch should leave the catalog untouched, got %v", err)
	}
	second := writeVersion("second", feature("one", valid))
	if report, err := ImportManifest(ctx, tx, second, false); err != nil || report.Zones != 1 {
		t.Fatalf("refresh: %+v, %v", report, err)
	}
	planner := Planner{DB: tx}
	at := model.Coordinates{Lng: 10, Lat: -30}
	coverage, err := planner.Coverage(ctx, at)
	if err != nil || coverage.PublishedKeepOutZones.Status != "covered" ||
		coverage.PublishedKeepOutZones.Source != manifest.Attribution || coverage.Airports.Status != "unavailable" {
		t.Fatalf("point coverage: %+v, %v", coverage.PublishedKeepOutZones, err)
	}
	zones, _, err := planner.Zones(ctx, ZoneArea{WholeCatalog: true, Country: manifest.Country})
	if err != nil || len(zones) != 1 {
		t.Fatalf("retired features included in map: %d zones, %v", len(zones), err)
	}
	if err := RetireManifestDataset(ctx, tx, manifest.DatasetID, manifest.Country, false); err != nil || fingerprint() != "" {
		t.Fatalf("first-load retirement: %v", err)
	}
	first = writeVersion("first", feature("one", valid)+","+feature("two", valid))
	if _, err := ImportManifest(ctx, tx, first, false); err != nil || fingerprint() != before {
		t.Fatalf("restore changed public IDs: %v", err)
	}
}

func TestFiveCountryRestrictionRoutes(t *testing.T) {
	dsn := os.Getenv("FIVE_CATALOG_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("FIVE_CATALOG_TEST_DATABASE_URL with the five-country release is required")
	}
	db, err := gorm.Open(postgres.Open(dsn))
	if err != nil {
		t.Fatal(err)
	}
	pool, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { pool.Close() })
	for _, source := range []string{"lfv-enr51", "faa-nsufr", "faa-sua"} {
		t.Run(source, func(t *testing.T) {
			var id string
			var lng, lat float64
			if err := db.Raw(`SELECT z.id_external, ST_X(r.geom), ST_Y(r.geom)
				FROM airspace_source_records r JOIN airspace_keep_out_zones z ON z.source_record_id=r.id
				WHERE r.source=? AND r.deleted_at IS NULL AND z.deleted_at IS NULL AND z.floor_ft=0
					AND z.vertical_reference IN ('AGL','MIXED')
				ORDER BY ST_NPoints(z.geom), r.feature_id LIMIT 1`, source).Row().Scan(&id, &lng, &lat); err != nil {
				t.Fatal(err)
			}
			route, err := (Planner{DB: db}).Compute(t.Context(), Request{Points: []RequiredPoint{
				{Name: "Inside restriction", Coordinates: model.Coordinates{Lng: lng, Lat: lat}},
				{Name: "Destination", Coordinates: model.Coordinates{Lng: lng + 0.01, Lat: lat}},
			}})
			if err != nil || route.Status != "conflict" ||
				!slices.ContainsFunc(route.KeepOutZones, func(zone model.KeepOutZone) bool { return zone.ID == id }) {
				t.Fatalf("expected conflict with restriction %s: %+v, error %v", id, route, err)
			}
		})
	}
	coverage, err := queryCoverage(db.WithContext(t.Context()), lineJSON([]point{{-83.05, 42.33}, {-83.00, 42.31}}), model.RouteOptions{})
	if err != nil || coverage.Status != "partial" || !slices.Contains(coverage.Unchecked, publishedAirspace) {
		t.Fatalf("expired or cross-border US scope must stay incomplete: %+v, %v", coverage, err)
	}

	tx := db.WithContext(t.Context()).Begin()
	t.Cleanup(func() { tx.Rollback() })
	if err := tx.Exec("UPDATE airspace_dataset_coverage SET fresh_until=now()-interval '1 day' WHERE country='SE' AND dataset_type=?", publishedRestrictions).Error; err != nil {
		t.Fatal(err)
	}
	stale, err := (Planner{DB: tx}).Coverage(t.Context(), model.Coordinates{Lng: 18.0498, Lat: 59.3423})
	if err != nil || stale.PublishedKeepOutZones.Status != "stale" || stale.Airports.Status != "covered" {
		t.Fatalf("stale coverage: %+v, %v", stale.PublishedKeepOutZones, err)
	}
}
