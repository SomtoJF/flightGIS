package chat

import "github.com/somtoJF/flightGIS/internal/model"

func tripVerdict(route *model.FlightRoute) string {
	if len(route.Geometry.Coordinates) < 2 {
		return noRouteVerdict(route)
	}
	weather := route.Weather
	if weather != nil && weather.Status == "conflict" {
		if weather.Detail != "" {
			return weather.Detail
		}
		return "Draft found, but no route passed the weather check for this departure."
	}

	terrain := route.Terrain
	switch {
	case terrain != nil && terrain.Status == "unavailable":
		return "Draft shown, but the elevation source is unavailable."
	case terrain != nil && terrain.Status != "checked":
		return "Draft shown, but terrain clearance remains unverified."
	case route.Status == "preview":
		return "Direct preview only because full route checks are incomplete."
	case route.Status != "draft":
		return "Draft found, but airspace checks are incomplete."
	case weather != nil && weather.Status == "unavailable":
		return "Draft found, but weather could not be verified for this departure."
	case weather != nil && len(weather.Warnings) > 0:
		return "Draft found, with forecast weather warnings along the route."
	case weather != nil && weather.Status == "checked":
		return "Draft found that avoids known keep-out zones and stays within the requested wind limit."
	case terrain != nil:
		return "Draft found that avoids known keep-out zones and meets the modeled terrain clearance."
	default:
		return "Draft found that avoids the known keep-out zones."
	}
}

func noRouteVerdict(route *model.FlightRoute) string {
	if route.Terrain != nil && route.Terrain.Status == "unavailable" {
		return "No draft verified because the elevation source is unavailable."
	}
	switch route.Status {
	case "conflict":
		if route.Terrain != nil && route.Terrain.Status == "conflict" {
			return "No draft found because the requested altitude is below the minimum terrain clearance."
		}
		return "No draft found because a required point intersects a keep-out zone."
	case "coverage_gap":
		return "No draft verified because elevation data is missing."
	case "search_limit":
		return "No draft verified within the planner's search limits."
	default:
		return "No draft verified because keep-out checks were unavailable."
	}
}
