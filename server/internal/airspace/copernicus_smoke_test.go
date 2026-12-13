//go:build gdal && cgo

package airspace

import (
	"context"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/somtoJF/flightGIS/internal/model"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestLiveUKTerrainAndObstacles(t *testing.T) {
	if os.Getenv("FLIGHTGIS_DEM_SMOKE") != "1" {
		t.Skip("public Copernicus smoke test disabled")
	}
	dem := NewCopernicusDEM()
	t.Run("Arthur's Seat", func(t *testing.T) {
		start, end := point{-3.183, 55.944}, point{-3.145, 55.944}
		ctx, cancel := context.WithTimeout(t.Context(), 25*time.Second)
		defer cancel()
		check := newTerrainCheck(ctx, dem, model.RouteOptions{})
		direct := check.line([]point{start, end})
		if direct.err != nil || direct.band.fits() {
			t.Fatalf("expected the public tile to block direct cruise: band %+v, %v", direct.band, direct.err)
		}
		request := terrainRequest(start, end)
		result, err := (Planner{Terrain: dem}).Compute(ctx, request)
		if err != nil || result.Terrain.Status != "checked" || len(result.Geometry.Coordinates) < 3 {
			t.Fatalf("expected a verified route around Arthur's Seat: %+v, %v", result, err)
		}
		assertTerrainRange(t, dem, request, result)
		t.Logf("direct %.0f m, detour %.0f m, cruise %.0f ft", Haversine(start, end), result.DistanceMeters, *result.Terrain.CruiseElevationFt)
	})
	t.Run("NATS tower", func(t *testing.T) {
		dsn := os.Getenv("UK_OBSTACLE_TEST_DATABASE_URL")
		if dsn == "" {
			t.Fatal("UK_OBSTACLE_TEST_DATABASE_URL with the UK Area 1 snapshot is required")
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

		start, end := point{-1.562, 51.4849028}, point{-1.556, 51.4849028}
		request := terrainRequest(start, end)
		check := newTerrainCheck(t.Context(), dem, request.Options)
		direct := check.line([]point{start, end})
		if direct.err != nil || !direct.band.fits() {
			t.Fatalf("fixture should have feasible terrain: band %+v, %v", direct.band, direct.err)
		}
		request.Options.ExtraClearanceMeters = 20
		result, err := (Planner{DB: db, Terrain: dem}).Compute(t.Context(), request)
		if err != nil {
			t.Fatal(err)
		}
		t.Logf("direct %.0f m, detour %.0f m, coverage %s", Haversine(start, end), result.DistanceMeters, result.Obstacles.Status)
		if result.Terrain == nil || result.Terrain.Status != "checked" || len(result.Geometry.Coordinates) < 3 ||
			!slices.ContainsFunc(result.DetourReasons, func(reason model.RouteDetourReason) bool {
				return reason.Kind == "obstacle" && strings.Contains(reason.Name, "UK0230A060F")
			}) {
			t.Fatalf("expected the published tower to force a detour, got %s, %s, %+v", result.Status, result.Detail, result.DetourReasons)
		}
		assertTerrainRange(t, dem, request, result)
		verifyEffectiveZones(t, db, result.Geometry.Coordinates, result.KeepOutZones)
	})
}
