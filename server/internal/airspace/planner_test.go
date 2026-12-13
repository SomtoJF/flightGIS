package airspace

import (
	"encoding/json"
	"errors"
	"math"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/somtoJF/flightGIS/internal/model"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestUKRouteZoneAltitude(t *testing.T) {
	for _, tc := range []struct {
		name, reference string
		floor, high     float64
		blocks          bool
	}{
		{"FL500 above an AGL draft", "STD", 50_000, 400, false},
		{"higher AGL request", "STD", 50_000, 401, true},
		{"lower flight level", "STD", 5_000, 400, true},
		{"unresolved vertical reference", "", 50_000, 400, true},
		{"surface restriction", "SFC", 0, 400, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			row := storedRouteZone{Source: ukSource, FloorReference: tc.reference, Floor: tc.floor}
			if applies, unresolved := routeZoneAltitude(row, tc.high, tc.high); applies != tc.blocks || unresolved != tc.blocks {
				t.Fatalf("applies %t, unresolved %t, want both %t", applies, unresolved, tc.blocks)
			}
		})
	}
}

func TestUKWaypointDraftWithPostGIS(t *testing.T) {
	dsn := os.Getenv("UK_OBSTACLE_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("UK PostGIS snapshot required")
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
	request := terrainRequest(point{-1.9767331, 53.3060573}, point{-1.9216903, 53.0020368}, point{-3.8435428, 52.9137669})
	request.Options = weatherOptions(time.Date(2026, 12, 13, 9, 21, 19, 0, time.UTC))
	*request.Options.AltitudeFt, *request.Options.CruiseAirspeedMps, *request.Options.MaxWindSpeedMps = 400, 16, 10
	for _, tc := range []struct {
		name, terrainStatus, weatherStatus string
		terrain                            TerrainSource
		gust                               float64
	}{
		{"complete terrain and calm winds", "checked", "checked", patchedTerrain(), 0},
		{"unavailable terrain source and departure gusts", "unavailable", "conflict", unavailableDEM{}, 12.8},
	} {
		t.Run(tc.name, func(t *testing.T) {
			forecast := forecastFixture(func(model.Coordinates, time.Time) *model.WeatherHour {
				return &model.WeatherHour{Gust10mMps: tc.gust}
			})
			route, err := (Planner{DB: db, Terrain: tc.terrain, Weather: forecast}).Compute(t.Context(), request)
			if err != nil {
				t.Fatal(err)
			}
			verifySavedPath(t, route.Geometry.Coordinates, request.Points, route.DistanceMeters)
			verifyEffectiveZones(t, db, route.Geometry.Coordinates, route.KeepOutZones)
			if !slices.ContainsFunc(route.KeepOutZones, func(z model.KeepOutZone) bool { return z.Name == "UPPER HULME" && z.DirectBlocker }) ||
				slices.ContainsFunc(route.KeepOutZones, func(z model.KeepOutZone) bool { return z.Name == "RPAS CORRIDOR" }) {
				t.Fatal("expected a detour around Upper Hulme with FL500 corridors excluded")
			}
			if route.Terrain == nil || route.Terrain.Status != tc.terrainStatus || route.Weather == nil || route.Weather.Status != tc.weatherStatus {
				t.Fatalf("terrain or weather status mismatch: terrain=%+v weather=%+v", route.Terrain, route.Weather)
			}
			if tc.gust > 0 && (route.Status != "draft_with_gaps" || route.Weather.ArrivalAt != nil || !strings.Contains(route.Weather.Detail, "12.8 m/s")) {
				t.Fatalf("expected a retained draft with explicit wind conflict: %s, %+v", route.Status, route.Weather)
			}
			if tc.gust == 0 && route.Weather.ArrivalAt == nil {
				t.Fatal("expected an ETA with the calm weather fixture")
			}
		})
	}
}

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
			Coordinates: model.Coordinates{Lng: 2.3, Lat: 48.85}},
		Geometry: json.RawMessage(`{"type":"Polygon","coordinates":[[[2.28,48.84],[2.32,48.84],[2.32,48.86],[2.28,48.86],[2.28,48.84]]]}`),
	}
	barrier := testAvoid
	barrier.Geometry = json.RawMessage(`{"type":"Polygon","coordinates":[[[2.28,48.25],[2.32,48.25],[2.32,49.45],[2.28,49.45],[2.28,48.25]]]}`)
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
		{name: "outside catalog", status: "preview", coverage: "unavailable", points: []RequiredPoint{location("Paris west", 2.25, 48.85), location("Paris east", 2.35, 48.85)}},
		{name: "avoid outside catalog", status: "draft_with_gaps", coverage: "unavailable", points: []RequiredPoint{location("Paris west", 2.25, 48.85), location("Paris east", 2.35, 48.85)}, avoid: []AvoidArea{testAvoid}, detour: true},
		{name: "search limit", status: "search_limit", coverage: "unavailable", points: []RequiredPoint{location("Paris west", 2.25, 48.85), location("Paris east", 2.35, 48.85)}, avoid: []AvoidArea{barrier}},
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
