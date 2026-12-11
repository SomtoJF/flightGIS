package airspace

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"fmt"
	"os"
	"slices"
	"testing"

	"github.com/somtoJF/flightGIS/internal/model"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestNATSArchiveChecksum(t *testing.T) {
	const stem = "EG_UAS_FR_DS_AREA1_FULL_20261126"
	var archive bytes.Buffer
	writer := zip.NewWriter(&archive)
	payload := []byte("published test data")
	for name, body := range map[string][]byte{
		stem + ".xml":    payload,
		stem + ".sha256": []byte(fmt.Sprintf("%x *%s.xml", sha256.Sum256(payload), stem)),
	} {
		file, err := writer.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := file.Write(body); err != nil {
			t.Fatal(err)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	actual, err := readNATSArchive(archive.Bytes(), "20261126")
	if err != nil || !bytes.Equal(actual, payload) {
		t.Fatalf("archive payload: %q, %v", actual, err)
	}
	if _, err := readNATSArchive(archive.Bytes(), "20261224"); err == nil {
		t.Fatal("accepted a different AIRAC release")
	}
}

func TestImportedUKRoutes(t *testing.T) {
	dsn := os.Getenv("UK_AIRSPACE_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("UK_AIRSPACE_TEST_DATABASE_URL with the NATS snapshot is required")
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
	tx := db.Begin()
	t.Cleanup(func() { tx.Rollback() })
	if err := tx.Exec("UPDATE airspace_dataset_coverage SET fresh_until=now()+interval '1 day' WHERE source=?", ukSource).Error; err != nil {
		t.Fatal(err)
	}
	planner := Planner{DB: tx}
	zones, coverage, err := planner.Zones(t.Context(), ZoneArea{WholeCatalog: true, Country: ukCountry})
	if err != nil || len(zones) == 0 || coverage.Status != "covered" || slices.Contains(coverage.Unchecked, publishedAirspace) {
		t.Fatalf("UK catalog: %d zones, %+v, %v", len(zones), coverage, err)
	}
	for _, zone := range zones {
		if zone.Source != ukSource {
			t.Fatalf("unexpected zone source %q", zone.Source)
		}
	}
	for _, test := range []struct {
		name, status, coverage string
		start, end             point
		detour, activationGap  bool
	}{
		{"clear", "draft", "covered", point{-3.37, 51.88}, point{-3.32, 51.88}, false, false},
		{"detour", "draft", "covered",
			point{-2.2676722, 57.246538402738764}, point{-2.193859861, 57.246538402738764}, true, false},
		{"unresolved activation", "draft_with_gaps", "covered",
			point{-2.2570789679949055, 50.72342911960043}, point{-2.222921032005095, 50.72342911960043}, true, true},
		{"cross-border", "draft_with_gaps", "partial", point{-7.42, 54.44}, point{-8.25, 54.44}, false, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			route, err := planner.Compute(t.Context(), ukTestRoute(test.start, test.end))
			if err != nil {
				t.Fatal(err)
			}
			if route.Status != test.status || route.Coverage.Status != test.coverage {
				t.Fatalf("status %q, coverage %+v, detail %q", route.Status, route.Coverage, route.Detail)
			}
			if test.detour && (len(route.Geometry.Coordinates) <= 2 || !slices.ContainsFunc(route.KeepOutZones,
				func(zone model.KeepOutZone) bool { return zone.DirectBlocker })) {
				t.Fatalf("expected detour around published zone, got %+v", route)
			}
			if test.activationGap && !slices.Contains(route.Coverage.Unchecked, unresolvedActivation) {
				t.Fatalf("missing activation gap: %+v", route.Coverage)
			}
		})
	}
	t.Run("stale release", func(t *testing.T) {
		if err := tx.Exec("UPDATE airspace_dataset_coverage SET fresh_until=now()-interval '1 day' WHERE source=?", ukSource).Error; err != nil {
			t.Fatal(err)
		}
		route, err := planner.Compute(t.Context(), ukTestRoute(point{-2.06, 51.62}, point{-2.06, 51.72}))
		if err != nil || route.Coverage.Status != "stale" || route.Status != "draft_with_gaps" || len(route.Geometry.Coordinates) <= 2 {
			t.Fatalf("stale release should keep blocking zones: %+v, %v", route, err)
		}
	})
}

func ukTestRoute(start, end point) Request {
	return Request{Points: []RequiredPoint{
		{Name: "Start", Coordinates: model.Coordinates{Lng: start[0], Lat: start[1]}},
		{Name: "End", Coordinates: model.Coordinates{Lng: end[0], Lat: end[1]}},
	}}
}
