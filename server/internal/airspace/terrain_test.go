package airspace

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"slices"
	"testing"
	"time"

	"github.com/somtoJF/flightGIS/internal/model"
)

type demFixture func(a, b point, halfWidth float64) (TerrainExtrema, error)

func (f demFixture) Extrema(_ context.Context, a, b point, halfWidth float64) (TerrainExtrema, error) {
	return f(a, b, halfWidth)
}

type terrainPatch struct {
	area   bounds
	meters float64
}

func patchedTerrain(patches ...terrainPatch) demFixture {
	return func(a, b point, halfWidth float64) (TerrainExtrema, error) {
		result := TerrainExtrema{LowPoint: a, HighPoint: a}
		corridor := segmentBounds(a, b).pad(halfWidth)
		for _, patch := range patches {
			if corridor.intersects(patch.area) {
				center := point{(patch.area.minX + patch.area.maxX) / 2, (patch.area.minY + patch.area.maxY) / 2}
				if patch.meters > result.HighMeters {
					result.HighMeters, result.HighPoint = patch.meters, center
				}
				if patch.meters < result.LowMeters {
					result.LowMeters, result.LowPoint = patch.meters, center
				}
			}
		}
		return result, nil
	}
}

func terrainRequest(points ...point) Request {
	request := Request{}
	for _, p := range points {
		request.Points = append(request.Points, RequiredPoint{Coordinates: model.Coordinates{Lng: p[0], Lat: p[1]}})
	}
	return request
}

func TestTerrainDetours(t *testing.T) {
	start, end := point{0, 0}, point{0.012, 0}
	for _, tc := range []struct {
		name   string
		meters float64
	}{
		{"ridge", 150},
		{"valley", -150},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dem := patchedTerrain(terrainPatch{bounds{0.005, -0.01, 0.007, 0.002}, tc.meters})
			request := terrainRequest(start, end)
			request.Options.WeatherAware = true
			result, err := (Planner{Terrain: dem}).Compute(t.Context(), request)
			if err != nil {
				t.Fatal(err)
			}
			if result.Terrain.Status != "checked" || result.DistanceMeters <= Haversine(start, end) ||
				len(result.DetourReasons) != 2 || len(result.Geometry.Coordinates) < 3 {
				t.Fatalf("missing terrain detour: %+v, terrain status %s", result, result.Terrain.Status)
			}
			if *result.Terrain.CruiseElevationFt != 100 || *result.Terrain.TightestClearanceFt != 100 ||
				result.Weather.Status != "unavailable" || result.Weather.ArrivalAt != nil {
				t.Fatalf("unexpected cruise or weather: %+v, %+v", result.Terrain, result.Weather)
			}
			if !slices.ContainsFunc(result.Geometry.Coordinates, func(p point) bool { return p[1] > 0.002 }) {
				t.Fatal("route missed the close pass")
			}
			assertTerrainRange(t, dem, request, result)
			raw, err := result.Value()
			if err != nil {
				t.Fatal(err)
			}
			var saved model.FlightRoute
			if err := saved.Scan(raw); err != nil {
				t.Fatal(err)
			}
			if len(saved.Terrain.Samples) != len(result.Terrain.Samples) ||
				saved.DetourReasons[0] != result.DetourReasons[0] || *saved.Terrain.CruiseElevationFt != 100 {
				t.Fatalf("profile or reasons lost on replay: %+v", saved)
			}
		})
	}
}

func TestTerrainSharesCruiseAcrossWaypoints(t *testing.T) {
	start, waypoint, end := point{0, 0}, point{0.006, 0}, point{0.018, 0}
	dem := patchedTerrain(
		terrainPatch{bounds{-0.001, -0.001, 0.001, 0.001}, 70},
		terrainPatch{bounds{0.011, -0.02, 0.014, 0.002}, -70},
	)
	request := terrainRequest(start, waypoint, end)
	check := newTerrainCheck(t.Context(), dem, request.Options)
	first := check.line([]point{start, waypoint})
	second := check.line([]point{waypoint, end})
	if !first.band.fits() || !second.band.fits() || first.band.intersect(second.band).fits() {
		t.Fatal("fixture must have individually feasible legs with disjoint altitude ranges")
	}
	result, err := (Planner{Terrain: dem}).Compute(t.Context(), request)
	if err != nil || result.Terrain.Status != "checked" || !slices.Contains(result.Geometry.Coordinates, waypoint) ||
		len(result.Geometry.Coordinates) <= 3 {
		t.Fatalf("expected verified detour via waypoint: %+v, %v", result, err)
	}
	assertTerrainRange(t, dem, request, result)
}

func assertTerrainRange(t *testing.T, dem TerrainSource, request Request, result *model.FlightRoute) {
	t.Helper()
	check := newTerrainCheck(t.Context(), dem, request.Options)
	line := check.line(result.Geometry.Coordinates)
	if line.err != nil || !line.band.fits() || math.Abs(*result.Terrain.CruiseElevationFt-line.band.low) > 1e-8 {
		t.Fatalf("final geometry has no shared cruise altitude: %+v", line)
	}
}

func TestTerrainCoverageAndSearchFailures(t *testing.T) {
	request := terrainRequest(point{0, 0}, point{0.008, 0})
	missing := demFixture(func(a, b point, _ float64) (TerrainExtrema, error) {
		return TerrainExtrema{}, errors.New("missing tile")
	})
	wall := patchedTerrain(terrainPatch{bounds{0.0035, -0.1, 0.0045, 0.1}, 150})
	for _, tc := range []struct {
		status string
		source TerrainSource
	}{
		{"unavailable", unavailableDEM{}},
		{"coverage_gap", missing},
		{"search_limit", wall},
	} {
		t.Run(tc.status, func(t *testing.T) {
			result, err := (Planner{Terrain: tc.source}).Compute(t.Context(), request)
			if err != nil || result.Status != "preview" || result.Terrain.Status != tc.status ||
				result.Terrain.CruiseElevationFt != nil || !slices.Contains(result.Coverage.Unchecked, "terrain") {
				t.Fatalf("unexpected fallback: %+v, %v", result, err)
			}
		})
	}
	ceiling := 99.0
	request.Options.CeilingFt = &ceiling
	if _, err := (Planner{Terrain: wall}).Compute(t.Context(), request); err == nil {
		t.Fatal("accepted minimum clearance above the ceiling")
	}
}

func TestObstacleBufferSurvivesTerrainShortcuts(t *testing.T) {
	obstacle := zone{KeepOutZone: model.KeepOutZone{Source: obstacleSource,
		Geometry: json.RawMessage(`{"type":"Polygon","coordinates":[[[0.005,-0.00045],[0.006,-0.00045],[0.006,0.00045],[0.005,0.00045],[0.005,-0.00045]]]}`)}}
	if err := obstacle.prepare(); err != nil {
		t.Fatal(err)
	}
	route := []point{{0, 0}, {0.011, 0}}
	check := newTerrainCheck(t.Context(), patchedTerrain(), model.RouteOptions{})
	path, err := findTerrainDetour(check, route, []zone{obstacle})
	if err != nil || len(path) < 3 {
		t.Fatalf("expected obstacle detour: %v, %v", path, err)
	}
	for i := 1; i < len(path); i++ {
		if obstacle.hits(path[i-1], path[i]) {
			t.Fatalf("shortcut intersects obstacle: %v", path)
		}
	}
}

func TestFixedAGLWeatherSearchRespectsObstacleAndTerrainGaps(t *testing.T) {
	obstacle := zone{KeepOutZone: model.KeepOutZone{Source: obstacleSource,
		Geometry: json.RawMessage(`{"type":"Polygon","coordinates":[[[8.01,9],[8.03,9],[8.03,9.02],[8.01,9.02],[8.01,9]]]}`)}}
	if err := obstacle.prepare(); err != nil {
		t.Fatal(err)
	}
	departure := time.Now().UTC().Truncate(time.Hour)
	options := weatherOptions(departure)
	altitude, clearance, speed := 180.0, 100.0, 25.0
	options.AltitudeFt, options.MinTerrainClearanceFt, options.CruiseAirspeedMps = &altitude, &clearance, &speed
	forecast := forecastFixture(func(p model.Coordinates, _ time.Time) *model.WeatherHour {
		if p.Lng > 8 && p.Lng < 8.25 && p.Lat > 8.75 && p.Lat < 9 {
			return &model.WeatherHour{Gust10mMps: 13}
		}
		return &model.WeatherHour{}
	})
	g := newWeatherGrid(t.Context(), forecast, options, departure)
	dem := demFixture(func(a, b point, halfWidth float64) (TerrainExtrema, error) {
		if segmentBounds(a, b).pad(halfWidth).intersects(bounds{8.04, 9.0, 8.06, 9.02}) {
			return TerrainExtrema{}, errTerrainGap
		}
		return TerrainExtrema{LowMeters: 15, HighMeters: 70}, nil
	})
	g.terrain = newTerrainCheck(t.Context(), dem, options)
	points := []point{{7.98, 8.995}, {8.10, 9.01}}
	if _, err := g.evaluate(points, departure, nil); !errors.Is(err, errWeatherLimit) {
		t.Fatalf("fixture should require a weather detour: %v", err)
	}
	path, err := findWeatherDetour(g, departure, points, []zone{obstacle})
	if err != nil || len(path) < 3 {
		t.Fatalf("missing weather detour: %v, %v", path, err)
	}
	for i := 1; i < len(path); i++ {
		if obstacle.hits(path[i-1], path[i]) {
			t.Fatal("weather detour intersects an obstacle")
		}
	}
	line := g.terrain.line(path)
	if line.err != nil || !line.band.fits() {
		t.Fatalf("weather detour crosses missing terrain: %+v", line)
	}
	profile := g.terrain.profile(line, path[0], "checked", "")
	if profile.CruiseElevationFt != nil || *profile.TightestClearanceFt != altitude || profile.ClimbPerformance != "unchecked" {
		t.Fatalf("fixed AGL profile changed altitude: %+v", profile)
	}
}
