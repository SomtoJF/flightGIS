package tools

import (
	"context"
	"encoding/json"
	"math"
	"time"

	"github.com/somtoJF/flightGIS/internal/aipi/types"
	"github.com/somtoJF/flightGIS/internal/model"
	"github.com/somtoJF/flightGIS/internal/weather"
)

const forecastTool = "GetWeatherForecast"
const etaTool = "CalculateETA"

var weatherTimeParameter = map[string]string{"type": "string", "description": "RFC3339 time with explicit timezone offset."}
var speedParameter = map[string]any{"type": "number", "exclusiveMinimum": 0}
var bearingParameter = map[string]any{"type": "number", "minimum": 0, "maximum": 360}

func weatherDefinitions(point, place map[string]any) []types.ToolDefinition {
	return []types.ToolDefinition{
		{Name: forecastTool, Description: "Get Open-Meteo hourly wind at 10, 80 and 120 m, 10 m gusts, precipitation and weather codes. Provide one place or coordinate pair, startAt and optional inclusive endAt. Times select their UTC forecast hour. Does not change route inputs.",
			Parameters: toolParameters(map[string]any{"location": point, "place": place, "startAt": weatherTimeParameter, "endAt": weatherTimeParameter}, "startAt")},
		{Name: etaTool, Description: "Calculate ETA for one constant-wind segment. True course is intended ground track. Wind direction is where the sustained wind comes from. Use m/s, meters, and degrees true.",
			Parameters: toolParameters(map[string]any{"departureAt": weatherTimeParameter, "distanceMeters": speedParameter,
				"cruiseAirspeedMps": speedParameter, "trueCourseDeg": bearingParameter,
				"windSpeedMps": map[string]any{"type": "number", "minimum": 0}, "windFromDeg": bearingParameter},
				"departureAt", "distanceMeters", "cruiseAirspeedMps", "trueCourseDeg", "windSpeedMps", "windFromDeg")},
	}
}

func (r *RouteTools) getWeatherForecast(ctx context.Context, arguments string) any {
	var input struct {
		Location *coordinateInput `json:"location"`
		Place    *locationQuery   `json:"place"`
		StartAt  string           `json:"startAt"`
		EndAt    string           `json:"endAt"`
	}
	if json.Unmarshal([]byte(arguments), &input) != nil || (input.Place == nil) == (input.Location == nil) {
		return lookupResult{Error: "Provide one named place or coordinate pair."}
	}
	start, err := weather.ParseTime(input.StartAt)
	if err != nil {
		return lookupResult{Error: err.Error()}
	}
	end := start
	if input.EndAt != "" {
		end, err = weather.ParseTime(input.EndAt)
		if err != nil {
			return lookupResult{Error: err.Error()}
		}
	}
	start, end = start.UTC().Truncate(time.Hour), end.UTC().Truncate(time.Hour)
	if end.Before(start) || end.Sub(start) >= 7*24*time.Hour {
		return lookupResult{Error: "Provide a forecast range of up to seven days in chronological order."}
	}
	point, valid := input.Location.coordinates()
	name := ""
	if input.Place != nil {
		lookupCtx, cancel := context.WithTimeout(ctx, lookupTimeout)
		defer cancel()
		result := r.geo.resolveSingle(lookupCtx, *input.Place)
		if result.Location == nil {
			return result
		}
		point, valid, name = result.Location.Coordinates, true, result.Location.LocationName
	}
	if !valid {
		return lookupResult{Error: "Provide valid coordinates."}
	}
	if r.planner.Weather == nil {
		return lookupResult{Error: "Weather unavailable. Retry the forecast."}
	}
	forecasts, err := r.planner.Weather.Forecast(ctx, []model.Coordinates{point}, start, end)
	if err != nil || len(forecasts) != 1 || len(forecasts[0].Hours) == 0 {
		return lookupResult{Error: "Weather unavailable for the requested hours. Check the forecast dates or retry."}
	}
	result := forecasts[0]
	available := make(map[time.Time]bool)
	for _, hour := range result.Hours {
		available[hour.Hour.UTC()] = true
	}
	var missing []time.Time
	for at := start; !at.After(end); at = at.Add(time.Hour) {
		if !available[at] {
			missing = append(missing, at)
		}
	}
	return struct {
		weather.Forecast
		Place        string            `json:"place,omitempty"`
		Location     model.Coordinates `json:"location"`
		MissingHours []time.Time       `json:"missingHours,omitempty"`
	}{result, name, point, missing}
}

func calculateETA(arguments string) any {
	var input struct {
		DepartureAt       string   `json:"departureAt"`
		DistanceMeters    float64  `json:"distanceMeters"`
		CruiseAirspeedMps float64  `json:"cruiseAirspeedMps"`
		TrueCourseDeg     *float64 `json:"trueCourseDeg"`
		WindSpeedMps      *float64 `json:"windSpeedMps"`
		WindFromDeg       *float64 `json:"windFromDeg"`
	}
	if json.Unmarshal([]byte(arguments), &input) != nil || !weather.Positive(input.DistanceMeters) ||
		!weather.Positive(input.CruiseAirspeedMps) || !validBearing(input.TrueCourseDeg) ||
		!validBearing(input.WindFromDeg) || input.WindSpeedMps == nil || *input.WindSpeedMps < 0 || !weather.Finite(*input.WindSpeedMps) {
		return lookupResult{Error: "Provide positive distance and cruise airspeed, nonnegative wind speed, and true bearings from 0 to 360 degrees."}
	}
	departure, err := weather.ParseTime(input.DepartureAt)
	if err != nil {
		return lookupResult{Error: err.Error()}
	}
	speed, wind, status := weather.Groundspeed(input.CruiseAirspeedMps, *input.TrueCourseDeg, model.Wind{SpeedMps: *input.WindSpeedMps, FromDeg: *input.WindFromDeg})
	result := map[string]any{"status": status, "windComponents": wind, "departureAt": departure}
	if status != "" {
		return result
	}
	seconds := input.DistanceMeters / speed
	if !weather.Finite(speed) || !weather.Finite(seconds) || seconds >= float64(math.MaxInt64)/float64(time.Second) {
		return lookupResult{Error: "The calculation exceeds the supported speed or duration range."}
	}
	arrival := departure.Add(time.Duration(seconds * float64(time.Second)))
	if arrival.Year() > 9999 {
		return lookupResult{Error: "Arrival exceeds the supported date range."}
	}
	result["status"], result["groundspeedMps"], result["durationSeconds"], result["arrivalAt"] = "calculated", speed, seconds, arrival
	return result
}

func validBearing(value *float64) bool { return value != nil && *value >= 0 && *value <= 360 }
