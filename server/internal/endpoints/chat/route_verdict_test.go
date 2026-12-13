package chat

import (
	"strings"
	"testing"

	"github.com/somtoJF/flightGIS/internal/model"
)

func TestTripVerdict(t *testing.T) {
	line := model.RouteLine{Coordinates: [][2]float64{{0, 0}, {1, 1}}}
	const windConflict = "Draft found, but forecast peak wind near the start at departure is 12.8 m/s, above the 10.0 m/s limit."
	for _, tc := range []struct {
		name  string
		route model.FlightRoute
		want  string
	}{
		{"blocked departure with airspace gaps", model.FlightRoute{Status: "draft_with_gaps", Geometry: line,
			Weather: &model.RouteWeather{Status: "conflict", Detail: windConflict}}, windConflict},
		{"terrain gap", model.FlightRoute{Status: "draft_with_gaps", Geometry: line,
			Terrain: &model.RouteTerrain{Status: "coverage_gap"}}, "terrain clearance remains unverified"},
		{"weather unavailable", model.FlightRoute{Status: "draft", Geometry: line,
			Weather: &model.RouteWeather{Status: "unavailable"}}, "weather could not be verified"},
		{"weather warnings", model.FlightRoute{Status: "draft", Geometry: line,
			Weather: &model.RouteWeather{Status: "checked", Warnings: []string{"Thunderstorms forecast"}}}, "forecast weather warnings"},
		{"weather checked", model.FlightRoute{Status: "draft", Geometry: line,
			Weather: &model.RouteWeather{Status: "checked"}}, "within the requested wind limit"},
		{"preview", model.FlightRoute{Status: "preview", Geometry: line}, "Direct preview only"},
		{"search exhausted", model.FlightRoute{Status: "search_limit"}, "within the planner's search limits"},
		{"point conflict", model.FlightRoute{Status: "conflict"}, "required point intersects a keep-out zone"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := tripVerdict(&tc.route); !strings.Contains(got, tc.want) {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
		})
	}
}
