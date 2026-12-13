package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/somtoJF/flightGIS/internal/aipi/types"
	"github.com/somtoJF/flightGIS/internal/airspace"
	"github.com/somtoJF/flightGIS/internal/model"
	"github.com/somtoJF/flightGIS/internal/weather"
)

type fixtureForecast func(context.Context, []model.Coordinates, time.Time, time.Time) ([]weather.Forecast, error)

func (f fixtureForecast) Forecast(ctx context.Context, points []model.Coordinates, start, end time.Time) ([]weather.Forecast, error) {
	return f(ctx, points, start, end)
}

func TestStandaloneWeatherTools(t *testing.T) {
	geo := testGeoapify(t, func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, collection(firstMatch))
	})
	provider := fixtureForecast(func(_ context.Context, points []model.Coordinates, start, end time.Time) ([]weather.Forecast, error) {
		if points[0] != (model.Coordinates{Lng: 3.38, Lat: 6.52}) || start.Hour() != 10 || end.Hour() != 11 {
			t.Fatalf("lookup or UTC window: %+v %v %v", points, start, end)
		}
		return []weather.Forecast{{
			GridCenter: model.Coordinates{Lng: 3.3984, Lat: 6.6189},
			Source:     model.WeatherSource{Provider: "Fixture", RetrievedAt: start},
			Hours:      []model.WeatherHour{{Hour: start, Gust10mMps: 6}},
		}}, nil
	})
	tools := NewRouteTools(geo, RouteState{}).WithPlanner(airspace.Planner{Weather: provider})
	for _, location := range []string{`"place":{"query":"National Theatre, Lagos"}`, `"location":{"lng":3.38,"lat":6.52}`} {
		args := `{` + location + `,"startAt":"2026-12-10T11:15:00+01:00","endAt":"2026-12-10T12:00:00+01:00"}`
		got, handled, err := tools.Call(t.Context(), types.ToolCall{Name: forecastTool, Arguments: args})
		if err != nil || !handled || !strings.Contains(got, `"gust10mMps":6`) ||
			!strings.Contains(got, `"missingHours":["2026-12-10T11:00:00Z"]`) || tools.Turn.Metadata != nil {
			t.Fatalf("forecast %s, %v", got, err)
		}
	}
	tools.WithPlanner(airspace.Planner{})
	got, _, err := tools.Call(t.Context(), types.ToolCall{Name: forecastTool,
		Arguments: `{"location":{"lng":3.38,"lat":6.52},"startAt":"2026-12-10T11:00:00Z"}`})
	if err != nil || !strings.Contains(got, "Weather unavailable") {
		t.Fatalf("missing forecast %s, %v", got, err)
	}

	got, handled, err := tools.Call(t.Context(), types.ToolCall{Name: etaTool, Arguments: `{"departureAt":"2026-12-10T11:00:00+01:00","distanceMeters":2400,"cruiseAirspeedMps":10,"trueCourseDeg":90,"windSpeedMps":2,"windFromDeg":90}`})
	if err != nil || !handled || !strings.Contains(got, `"arrivalAt":"2026-12-10T11:05:00+01:00"`) ||
		!strings.Contains(got, `"groundspeedMps":8`) || !strings.Contains(got, `"durationSeconds":300`) {
		t.Fatalf("ETA %s, %v", got, err)
	}
}

func TestWeatherRouteInputPersistence(t *testing.T) {
	start := RouteEndpoint{Resolved: &model.Location{Coordinates: model.Coordinates{Lng: 3.3, Lat: 6.5}}}
	end := RouteEndpoint{Resolved: &model.Location{Coordinates: model.Coordinates{Lng: 3.4, Lat: 6.5}}}
	state := RouteState{Start: start, End: end}
	tools := NewRouteTools(Geoapify{}, state)
	automatic := tools.compute(t.Context(), `{"weatherAware":true,"cruiseAirspeedMps":9}`)
	if route, ok := automatic.(*model.FlightRoute); !ok || route.Weather == nil ||
		route.Weather.Status != "unavailable" || !strings.Contains(route.Weather.Detail, "automatic cruise") {
		t.Fatalf("automatic cruise weather: %+v", automatic)
	}
	raw, err := json.Marshal(tools.Turn.Metadata)
	if err != nil {
		t.Fatal(err)
	}
	var metadata model.RouteMetadata
	if err := json.Unmarshal(raw, &metadata); err != nil {
		t.Fatal(err)
	}
	state.Apply(model.Message{RouteMetadata: &metadata})
	tools = NewRouteTools(Geoapify{}, state)
	got := tools.compute(t.Context(), `{"departureAt":"2026-12-10T11:00:00+01:00","maxWindSpeedMps":11,"altitudeFt":150}`)
	if route, ok := got.(*model.FlightRoute); !ok || route.Weather == nil || route.Weather.Status != "unavailable" {
		t.Fatalf("valid follow-up: %+v", got)
	}
	got = tools.compute(t.Context(), `{"weatherAware":false}`)
	if route, ok := got.(*model.FlightRoute); !ok || route.Weather != nil {
		t.Fatalf("airspace-only follow-up: %+v", got)
	}
	for _, bad := range []string{`{"departureAt":"2026-12-10T11:00:00"}`, `{"maxWindSpeedMps":0}`, `{"cruiseAirspeedMps":-1}`, `{"maxWindSpeedMps":1e400}`} {
		if _, err := updateOptions(state.Options, bad); err == nil {
			t.Fatalf("accepted %v", bad)
		}
	}
}

func TestExplicitPreviewReplacesSavedWeatherMode(t *testing.T) {
	saved := model.RouteOptions{WeatherAware: true, DepartureAt: "2026-12-12T07:00:00+01:00"}
	preview, err := updateOptions(saved, `{"preview":true}`)
	if err != nil || !preview.Preview || preview.WeatherAware || preview.DepartureAt != saved.DepartureAt {
		t.Fatalf("unexpected preview: %+v (%v)", preview, err)
	}
}

func TestWeatherRouteReplacesSavedPreview(t *testing.T) {
	provider := fixtureForecast(func(_ context.Context, points []model.Coordinates, start, end time.Time) ([]weather.Forecast, error) {
		forecasts := make([]weather.Forecast, len(points))
		for i, point := range points {
			forecasts[i].GridCenter = point
			for at := start; !at.After(end); at = at.Add(time.Hour) {
				forecasts[i].Hours = append(forecasts[i].Hours, model.WeatherHour{Hour: at})
			}
		}
		return forecasts, nil
	})
	altitude, speed, limit := 400.0, 6.0, 10.7
	state := RouteState{
		Start: RouteEndpoint{Resolved: &model.Location{Coordinates: model.Coordinates{Lng: 3.3, Lat: 6.5}}},
		End:   RouteEndpoint{Resolved: &model.Location{Coordinates: model.Coordinates{Lng: 3.4, Lat: 6.5}}},
		Options: model.RouteOptions{
			Preview: true, AircraftModel: "DJI Mini 4 Pro", DepartureAt: "2026-12-12T07:00:00+01:00",
			AltitudeFt: &altitude, CruiseAirspeedMps: &speed, MaxWindSpeedMps: &limit,
		},
	}
	for _, tc := range []struct {
		name, args   string
		savedWeather bool
	}{
		{"explicit weather", `{"weatherAware":true}`, false},
		{"implicit weather", `{"cruiseAirspeedMps":6}`, false},
		{"conflicting flags", `{"preview":true,"weatherAware":true}`, false},
		{"retry saved conflict", `{}`, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			state.Options.WeatherAware = tc.savedWeather
			tools := NewRouteTools(Geoapify{}, state).WithPlanner(airspace.Planner{Weather: provider})
			got := tools.compute(t.Context(), tc.args)
			route, ok := got.(*model.FlightRoute)
			if !ok || route.Weather == nil || route.Weather.Status != "checked" || route.Weather.ArrivalAt == nil {
				t.Fatalf("expected weather-aware ETA, got %+v", got)
			}
			if tools.Turn.Metadata == nil || tools.Turn.Metadata.Options == nil || tools.Turn.Metadata.Options.Preview {
				t.Fatal("preview reset was not persisted")
			}
		})
	}
}
