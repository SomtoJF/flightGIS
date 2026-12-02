package airspace

import (
	"encoding/json"
	"errors"
	"math"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/somtoJF/flightGIS/internal/model"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestImportedNigeriaRoutes(t *testing.T) {
	dsn := os.Getenv("AIRSPACE_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("AIRSPACE_TEST_DATABASE_URL with the Nigeria snapshot is required")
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
	planner := Planner{DB: db}
	location := func(name string, lng, lat float64) RequiredPoint {
		return RequiredPoint{Name: name, Coordinates: model.Coordinates{Lng: lng, Lat: lat}}
	}
	start := location("South of Abuja airport", 7.26317, 8.86)
	end := location("North of Abuja airport", 7.26317, 9.17)
	waypoint1 := location("Southwest waypoint", 7.16, 8.83)
	waypoint2 := location("Northwest waypoint", 7.10, 9.20)
	clearStart, clearEnd := location("Clear start", 7.90, 9.05), location("Clear destination", 8.00, 9.05)
	testAvoid := AvoidArea{
		ID: "park", Location: model.Location{LocationName: "Selected park", Attribution: "Geoapify",
			Coordinates: model.Coordinates{Lng: -.1, Lat: 51.5}},
		Geometry: json.RawMessage(`{"type":"Polygon","coordinates":[[[-0.12,51.49],[-0.08,51.49],[-0.08,51.51],[-0.12,51.51],[-0.12,51.49]]]}`),
	}
	barrier := testAvoid
	barrier.Geometry = json.RawMessage(`{"type":"Polygon","coordinates":[[[-0.12,50.9],[-0.08,50.9],[-0.08,52.1],[-0.12,52.1],[-0.12,50.9]]]}`)
	for _, tc := range []struct {
		name, status, coverage string
		points                 []RequiredPoint
		avoid                  []AvoidArea
		options                model.RouteOptions
		detour                 bool
	}{
		{name: "clear", status: "draft", coverage: "covered", points: []RequiredPoint{clearStart, clearEnd}},
		{name: "detour", status: "draft", coverage: "covered", points: []RequiredPoint{start, end}, detour: true},
		{name: "ordered waypoints", status: "draft", coverage: "covered", points: []RequiredPoint{start, waypoint1, waypoint2, end}},
		{name: "conflict", status: "conflict", coverage: "covered", points: []RequiredPoint{location("Airport center", 7.26317, 9.00679), end}},
		{name: "extra clearance", status: "conflict", coverage: "covered", points: []RequiredPoint{start, end}, options: model.RouteOptions{ExtraClearanceMeters: 6500}},
		{name: "cross-border", status: "draft_with_gaps", coverage: "partial", points: []RequiredPoint{location("Benin", 2.58, 7.10), location("Nigeria", 3.02, 7.10)}},
		{name: "outside catalog", status: "preview", coverage: "unavailable", points: []RequiredPoint{location("London west", -0.15, 51.5), location("London east", -0.05, 51.5)}},
		{name: "avoid outside catalog", status: "draft_with_gaps", coverage: "unavailable", points: []RequiredPoint{location("London west", -0.15, 51.5), location("London east", -0.05, 51.5)}, avoid: []AvoidArea{testAvoid}, detour: true},
		{name: "search limit", status: "search_limit", coverage: "unavailable", points: []RequiredPoint{location("London west", -0.15, 51.5), location("London east", -0.05, 51.5)}, avoid: []AvoidArea{barrier}},
		{name: "clearance detour", status: "draft", coverage: "covered", points: []RequiredPoint{start, end}, options: model.RouteOptions{ExtraClearanceMeters: 600}, detour: true},
		{name: "explicit preview", status: "preview", coverage: "unchecked", points: []RequiredPoint{start, end}, options: model.RouteOptions{Preview: true}},
		{name: "unsupported profile", status: "preview", coverage: "unchecked", points: []RequiredPoint{start, end}, options: model.RouteOptions{Profile: "commercial"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := Request{Points: tc.points, Avoid: tc.avoid, Options: tc.options}
			route, err := planner.Compute(t.Context(), req)
			if err != nil {
				t.Fatal(err)
			}
			if route.Status != tc.status || route.Coverage.Status != tc.coverage {
				t.Fatalf("status = %q, coverage = %q, detail = %q", route.Status, route.Coverage.Status, route.Detail)
			}
			path := route.Geometry.Coordinates
			if tc.status == "conflict" || tc.status == "search_limit" {
				if len(path) != 0 || len(route.KeepOutZones) == 0 || (tc.status == "conflict" && route.Detail == "") {
					t.Fatal("conflict missing zone or detail")
				}
				return
			}
			if tc.detour && (len(path) <= len(tc.points) || !slices.ContainsFunc(route.KeepOutZones, func(zone model.KeepOutZone) bool { return zone.DirectBlocker })) {
				t.Fatalf("missing detour or blocker: %+v", route)
			}
			verifySavedPath(t, path, tc.points, route.DistanceMeters)
			if strings.HasPrefix(tc.status, "draft") {
				verifyImportedZones(t, db, path)
				verifyEffectiveZones(t, db, path, route.KeepOutZones)
			}
		})
	}
	t.Run("missing avoid polygon", func(t *testing.T) {
		_, err := planner.Compute(t.Context(), Request{Points: []RequiredPoint{clearStart, clearEnd},
			Avoid: []AvoidArea{{Location: model.Location{LocationName: "Unknown park"}}}})
		var avoidErr *AvoidError
		if !errors.As(err, &avoidErr) {
			t.Fatalf("expected avoid boundary error, got %v", err)
		}
	})
	t.Run("stale catalog", func(t *testing.T) {
		tx := db.Begin()
		t.Cleanup(func() { tx.Rollback() })
		if err := tx.Exec("UPDATE airspace_dataset_coverage SET fresh_until=now()-interval '1 day' WHERE country='NG'").Error; err != nil {
			t.Fatal(err)
		}
		route, err := (Planner{DB: tx}).Compute(t.Context(), Request{Points: []RequiredPoint{start, end}})
		if err != nil {
			t.Fatal(err)
		}
		if route.Coverage.Status != "stale" || route.Status != "draft_with_gaps" || len(route.Geometry.Coordinates) <= 2 {
			t.Fatalf("stale catalog route: %s, %s, %s", route.Coverage.Status, route.Status, route.Detail)
		}
	})
	coverage, err := planner.Coverage(t.Context(), clearStart.Coordinates)
	if err != nil || coverage.Status != "covered" {
		t.Fatalf("read-only coverage: %s, %v", coverage.Status, err)
	}
}

func verifySavedPath(t *testing.T, path []point, required []RequiredPoint, distance float64) {
	t.Helper()
	var sum float64
	next := 0
	for i, p := range path {
		if i > 0 {
			sum += Haversine(path[i-1], p)
		}
		if next < len(required) && p == (point{required[next].Coordinates.Lng, required[next].Coordinates.Lat}) {
			next++
		}
	}
	if next != len(required) || distance <= 0 || math.Abs(sum-distance) > 1e-7 {
		t.Fatalf("required points or distance disagree with saved line: %v, %v", path, distance)
	}
}

func verifyImportedZones(t *testing.T, db *gorm.DB, path []point) {
	t.Helper()
	var intersections int
	err := db.Raw(`SELECT count(*) FROM airspace_keep_out_zones WHERE deleted_at IS NULL
		AND ST_Intersects(geom,ST_SetSRID(ST_GeomFromGeoJSON(?),4326))`, lineJSON(path)).Row().Scan(&intersections)
	if err != nil || intersections > 0 {
		t.Fatalf("saved line intersects %d imported zones: %v", intersections, err)
	}
}

func verifyEffectiveZones(t *testing.T, db *gorm.DB, path []point, zones []model.KeepOutZone) {
	t.Helper()
	for _, zone := range zones {
		var intersects bool
		err := db.Raw(`SELECT ST_Intersects(ST_GeomFromGeoJSON(?), ST_GeomFromGeoJSON(?))`,
			string(zone.Geometry), lineJSON(path)).Row().Scan(&intersects)
		if err != nil || intersects {
			t.Fatalf("saved line intersects effective zone %s: %v", zone.Name, err)
		}
	}
}
