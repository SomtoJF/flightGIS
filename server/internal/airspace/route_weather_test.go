package airspace

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/somtoJF/flightGIS/internal/model"
	"github.com/somtoJF/flightGIS/internal/weather"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

type forecastFixture func(model.Coordinates, time.Time) *model.WeatherHour

func (f forecastFixture) Forecast(_ context.Context, points []model.Coordinates, start, end time.Time) ([]weather.Forecast, error) {
	results := make([]weather.Forecast, len(points))
	for i, point := range points {
		results[i].GridCenter = model.Coordinates{Lng: point.Lng + 0.025, Lat: point.Lat}
		results[i].Source = model.WeatherSource{Provider: "Fixture", Model: "Test", RetrievedAt: start}
		for at := start; !at.After(end); at = at.Add(time.Hour) {
			if sample := f(point, at); sample != nil {
				sample.Hour = at
				results[i].Hours = append(results[i].Hours, *sample)
			}
		}
	}
	return results, nil
}

func weatherOptions(departure time.Time) model.RouteOptions {
	airspeed, limit, altitude := 10.0, 12.0, 0.0
	return model.RouteOptions{WeatherAware: true, DepartureAt: departure.Format(time.RFC3339),
		CruiseAirspeedMps: &airspeed, MaxWindSpeedMps: &limit, AltitudeFt: &altitude}
}

func TestWeatherSplitsCellsAndHours(t *testing.T) {
	hour := time.Now().UTC().Truncate(time.Hour)
	departure := hour.Add(59 * time.Minute)
	path := []point{{3.24, 6.6}, {3.3, 6.6}}
	fixture := func(block bool) forecastFixture {
		return func(p model.Coordinates, at time.Time) *model.WeatherHour {
			sample := &model.WeatherHour{}
			if at.After(hour) {
				sample.Wind10m = model.Wind{SpeedMps: 5, FromDeg: 90}
			}
			if at.After(hour) && p.Lng > 3.25 && block {
				sample.Gust10mMps = 13
			}
			return sample
		}
	}
	options := weatherOptions(departure)
	g := newWeatherGrid(t.Context(), fixture(false), options, departure)
	trace := newWeatherTrace()
	arrival, err := g.evaluate(path, departure, trace)
	if err != nil || len(trace.segments) != 3 || len(trace.cells) != 2 || len(trace.hours) != 2 {
		t.Fatalf("arrival %v, trace %+v, err %v", arrival, trace, err)
	}
	if !trace.segments[0].EndAt.Equal(hour.Add(time.Hour)) || trace.segments[1].To[0] != 3.25 ||
		math.Abs(trace.segments[2].GroundspeedMps-5) > 0.00001 ||
		arrival.Sub(departure).Seconds() <= Haversine(path[0], path[1])/10 {
		t.Fatalf("expected delay from the second hour: %+v", trace.segments)
	}
	g = newWeatherGrid(t.Context(), fixture(true), options, departure)
	if _, err := g.evaluate(path, departure, nil); !errors.Is(err, errWeatherLimit) {
		t.Fatalf("gust limit: %v", err)
	}
	// The same geometry clears the gust cell before the forecast changes at this departure.
	early := hour.Add(30 * time.Minute)
	g = newWeatherGrid(t.Context(), fixture(true), weatherOptions(early), early)
	if _, err := g.evaluate(path, early, nil); err != nil {
		t.Fatalf("earlier departure: %v", err)
	}
}

func TestWeatherUnavailableAndWarnings(t *testing.T) {
	departure := time.Now().UTC().Truncate(time.Hour)
	request := Request{Points: []RequiredPoint{
		{Coordinates: model.Coordinates{Lng: 3.2, Lat: 6.6}},
		{Coordinates: model.Coordinates{Lng: 3.21, Lat: 6.6}},
	}, Options: weatherOptions(departure)}
	for _, tt := range []struct {
		name, status string
		provider     weather.Provider
	}{
		{"no provider", "unavailable", nil},
		{"missing hour", "unavailable", forecastFixture(func(model.Coordinates, time.Time) *model.WeatherHour { return nil })},
		{"rain and thunderstorm", "checked", forecastFixture(func(model.Coordinates, time.Time) *model.WeatherHour {
			return &model.WeatherHour{PrecipitationMm: 1, WeatherCode: 95}
		})},
	} {
		t.Run(tt.name, func(t *testing.T) {
			route, err := (Planner{Weather: tt.provider}).Compute(t.Context(), request)
			if err != nil || route.Weather == nil || route.Weather.Status != tt.status || len(route.Geometry.Coordinates) != 2 {
				t.Fatalf("route %+v, err %v", route, err)
			}
			w := route.Weather
			if tt.status == "unavailable" {
				if w.RetryPrompt == "" || w.ArrivalAt != nil || !slices.Contains(route.Coverage.Unchecked, "weather") {
					t.Fatalf("invalid weather fallback: %+v", w)
				}
				return
			}
			if len(w.Warnings) != 2 || w.ArrivalAt == nil || !w.HeightClamped || w.WindHeightMeters != 10 ||
				slices.Contains(route.Coverage.Unchecked, "weather") {
				t.Fatalf("invalid warnings or height: %+v", w)
			}
			raw, err := route.Value()
			if err != nil {
				t.Fatal(err)
			}
			var saved model.FlightRoute
			if err := saved.Scan(raw); err != nil {
				t.Fatal(err)
			}
			if saved.Weather.Cells[0].GridCenter != w.Cells[0].GridCenter ||
				!saved.Weather.ArrivalAt.Equal(*w.ArrivalAt) || len(saved.Weather.Segments) != len(w.Segments) {
				t.Fatalf("saved route weather changed: %+v", saved.Weather)
			}
		})
	}
}

func TestWeatherDetourWithPostGIS(t *testing.T) {
	dsn := os.Getenv("AIRSPACE_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("PostGIS fixture required")
	}
	db, err := gorm.Open(postgres.Open(dsn))
	if err != nil {
		t.Fatal(err)
	}
	pool, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	hour := time.Now().UTC().Truncate(time.Hour)
	departure := hour.Add(55 * time.Minute)
	options := weatherOptions(departure)
	fast := 25.0
	options.CruiseAirspeedMps = &fast
	// Required points straddle a windy area, with an explicit keep-out zone on its north side.
	points := []RequiredPoint{
		{Coordinates: model.Coordinates{Lng: 7.95, Lat: 8.99}},
		{Coordinates: model.Coordinates{Lng: 7.97, Lat: 8.99}},
		{Coordinates: model.Coordinates{Lng: 8.1, Lat: 9.007}},
	}
	avoid := AvoidArea{ID: "protected", Location: model.Location{LocationName: "Fixture"},
		Geometry: json.RawMessage(`{"type":"Polygon","coordinates":[[[8.01,9.01],[8.08,9.01],[8.08,9.03],[8.01,9.03],[8.01,9.01]]]}`)}
	fixture := forecastFixture(func(p model.Coordinates, at time.Time) *model.WeatherHour {
		sample := &model.WeatherHour{}
		if p.Lng > 8 && p.Lng < 8.25 && p.Lat > 8.75 && p.Lat < 9 && at.Equal(hour) {
			sample.Gust10mMps = 13
		}
		return sample
	})
	planner := Planner{DB: db, Weather: fixture}
	route, err := planner.Compute(t.Context(), Request{Points: points, Avoid: []AvoidArea{avoid}, Options: options})
	if err != nil || route.Weather == nil || route.Weather.Status != "checked" || !route.Weather.Detoured {
		t.Fatalf("no verified detour: %+v, %v", route.Weather, err)
	}
	verifySavedPath(t, route.Geometry.Coordinates, points, route.DistanceMeters)
	verifyEffectiveZones(t, db, route.Geometry.Coordinates, route.KeepOutZones)
	baselineTime := 0.0
	for i := 1; i < len(points); i++ {
		a, b := points[i-1].Coordinates, points[i].Coordinates
		baselineTime += Haversine(point{a.Lng, a.Lat}, point{b.Lng, b.Lat}) / fast
	}
	if route.Weather.DurationSeconds <= baselineTime {
		t.Fatalf("detour time %v <= baseline %v", route.Weather.DurationSeconds, baselineTime)
	}
	if len(route.Weather.CheckedHours) < 2 {
		t.Fatalf("detour should cross into the next hour: %+v", route.Weather.CheckedHours)
	}
}
