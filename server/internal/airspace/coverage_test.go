package airspace

import (
	"context"
	"errors"
	"math"
	"os"
	"testing"

	"github.com/somtoJF/flightGIS/internal/model"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestPointTerrainCoverage(t *testing.T) {
	location := model.Coordinates{Lng: -3.1883, Lat: 55.9533}
	terrain := func(sample TerrainExtrema, err error) TerrainSource {
		return demFixture(func(a, b point, width float64) (TerrainExtrema, error) {
			if a != (point{location.Lng, location.Lat}) || b != a || width != 0 {
				t.Errorf("expected a point sample, got %v %v %v", a, b, width)
			}
			return sample, err
		})
	}
	for _, tc := range []struct {
		name, status string
		source       TerrainSource
	}{
		{"covered", "covered", terrain(TerrainExtrema{LowMeters: -10, HighMeters: -10}, nil)},
		{"missing", "coverage_gap", terrain(TerrainExtrema{}, errTerrainGap)},
		{"unreadable", "coverage_gap", terrain(TerrainExtrema{}, errors.New("raster read failed"))},
		{"invalid sample", "coverage_gap", terrain(TerrainExtrema{HighMeters: math.NaN()}, nil)},
		{"disabled", "unavailable", unavailableDEM{}},
		{"timed out", "unavailable", terrain(TerrainExtrema{}, context.DeadlineExceeded)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			coverage, err := (Planner{Terrain: tc.source}).Coverage(t.Context(), location)
			if coverage.Terrain.Status != tc.status || coverage.Airports.Status != "unavailable" ||
				coverage.PublishedKeepOutZones.Status != "unavailable" {
				t.Fatalf("coverage = %+v, error = %v", *coverage.Terrain, err)
			}
		})
	}
}

func TestImportedPointCoverage(t *testing.T) {
	dsn := os.Getenv("POINT_COVERAGE_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("POINT_COVERAGE_TEST_DATABASE_URL with Nigeria and UK snapshots is required")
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
	edinburgh := model.Coordinates{Lng: -3.1883, Lat: 55.9533}
	abuja := model.Coordinates{Lng: 7.3986, Lat: 9.0765}
	tx := db.Begin()
	t.Cleanup(func() { tx.Rollback() })
	if err := tx.Exec("UPDATE airspace_dataset_coverage SET fresh_until = now() + interval '1 day' WHERE source IN ?",
		[]string{airportSource, ukSource}).Error; err != nil {
		t.Fatal(err)
	}
	var boundary model.Coordinates
	if err := tx.Raw(`SELECT ST_X(p), ST_Y(p) FROM (
		SELECT ST_PointN(ST_ExteriorRing(ST_GeometryN(geom, 1)), 1) AS p
		FROM airspace_dataset_coverage WHERE source = ? AND country = 'NG' AND deleted_at IS NULL) edge`,
		airportSource).Row().Scan(&boundary.Lng, &boundary.Lat); err != nil {
		t.Fatal(err)
	}
	missing := demFixture(func(_, _ point, _ float64) (TerrainExtrema, error) {
		return TerrainExtrema{}, errTerrainGap
	})
	planner := Planner{DB: tx, Terrain: missing}
	for _, tc := range []struct {
		name, airports, zones string
		at                    model.Coordinates
	}{
		{"Edinburgh", "unavailable", "covered", edinburgh},
		{"Abuja", "covered", "unavailable", abuja},
		{"outside", "unavailable", "unavailable", model.Coordinates{Lng: 2.3522, Lat: 48.8566}},
		{"boundary", "covered", "unavailable", boundary},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := planner.Coverage(t.Context(), tc.at)
			if err != nil || got.Airports.Status != tc.airports || got.PublishedKeepOutZones.Status != tc.zones ||
				got.Terrain.Status != "coverage_gap" {
				t.Fatalf("airport=%+v zones=%+v terrain=%+v err=%v", *got.Airports, *got.PublishedKeepOutZones, *got.Terrain, err)
			}
		})
	}
	if err := tx.Exec("UPDATE airspace_dataset_coverage SET fresh_until = now() - interval '1 day' WHERE source = ?", ukSource).Error; err != nil {
		t.Fatal(err)
	}
	stale, err := planner.Coverage(t.Context(), edinburgh)
	if err != nil || stale.PublishedKeepOutZones.Status != "stale" || stale.PublishedKeepOutZones.FreshUntil == nil ||
		stale.PublishedKeepOutZones.Source != publishedCoverageSource {
		t.Fatalf("stale coverage = %+v, err=%v", *stale.PublishedKeepOutZones, err)
	}
	if err := tx.Rollback().Error; err != nil {
		t.Fatal(err)
	}
	planner.Terrain = demFixture(func(_, _ point, _ float64) (TerrainExtrema, error) {
		return TerrainExtrema{LowMeters: 40, HighMeters: 40}, nil
	})
	got, err := planner.Coverage(t.Context(), abuja)
	if err == nil || got.Terrain.Status != "covered" || got.Airports.Status != "unavailable" ||
		got.PublishedKeepOutZones.Status != "unavailable" {
		t.Fatalf("database failure: coverage=%+v, terrain=%+v, err=%v", got, *got.Terrain, err)
	}
}

func TestPointCheckDeadlinePreservesCompletedResults(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	release := make(chan struct{})
	defer close(release)
	slow := startPointCheck(ctx, terrainSourceName, func(_ context.Context, _ *pointCheck) {
		<-release
	})
	fast := startPointCheck(ctx, airportSource, func(_ context.Context, check *pointCheck) {
		check.Status = "covered"
	})
	completed := fast()
	cancel()
	if result := slow(); result.Status != "unavailable" || !errors.Is(result.err, context.Canceled) ||
		completed.Status != "covered" {
		t.Fatalf("slow=%+v fast=%+v", result, completed)
	}
}
